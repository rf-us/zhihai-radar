package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rf-us/zhihai-radar/internal/reef"
	"github.com/rf-us/zhihai-radar/internal/store"
)

// handleAdoptPreview POST /api/opportunities/{id}/adopt/preview
// 只读预检：将要创建什么、编码是否冲突、需要管理员权限。
func (s *Server) handleAdoptPreview(w http.ResponseWriter, r *http.Request, sess *session) {
	// 预检阶段就拦非管理员：不要等用户点"采纳"才 403（issue #6 验收）。
	if !s.canAdopt(sess) {
		writeErr(w, http.StatusForbidden, "采纳预检需要管理员账号")
		return
	}
	in, err := s.buildAdoptInput(r.Context(), sess, r.PathValue("id"))
	if err != nil {
		writeAdoptErr(w, err)
		return
	}
	var out reef.AdoptPreview
	err = s.retryReef(sess, func() error {
		var callErr error
		out, callErr = s.reef.AdoptPreview(r.Context(), sess.token, in)
		return callErr
	})
	if err != nil {
		writeReefErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleAdopt POST /api/opportunities/{id}/adopt
// 采纳 Saga：建产品 → 建零件（写供应商）→ 建 BOM → 记录 adoption。
func (s *Server) handleAdopt(w http.ResponseWriter, r *http.Request, sess *session) {
	if s.cfg.ReadOnly {
		writeErr(w, http.StatusForbidden, "当前为只读演示模式，已采纳写回被禁用")
		return
	}
	if !s.canAdopt(sess) {
		writeErr(w, http.StatusForbidden, "采纳需要管理员账号")
		return
	}
	unlock := s.lockAdoption(r.PathValue("id"))
	defer unlock()
	in, err := s.buildAdoptInput(r.Context(), sess, r.PathValue("id"))
	if err != nil {
		writeAdoptErr(w, err)
		return
	}
	var res reef.AdoptResult
	err = s.retryReef(sess, func() error {
		var callErr error
		res, callErr = s.reef.Adopt(r.Context(), sess.token, in)
		return callErr
	})

	// 无论成败都记一条 adoption，便于回查（ok 有部分唯一索引挡重复）。
	// exists 也必须按原样记录：它是"此前已成功、本次未重复写入"，不是失败。
	status := res.Status
	if status == "" {
		status = "failed"
	}
	_ = s.st.SaveAdoption(r.Context(), &store.Adoption{
		OpportunityID: in.OpportunityID, ReefBase: s.cfg.ReefBase,
		ProductID: res.ProductID, BOMCreated: res.BOMCreated, BOMSkipped: res.BOMSkipped,
		Status: status, Message: res.Message, Operator: operatorOf(sess),
		CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		// Saga 已经尝试回滚；把状态与原因透给前端，不压成 500。
		writeJSON(w, http.StatusOK, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type adoptionReceipt struct {
	ProductID   int64  `json:"product_id"`
	ProductCode string `json:"code"`
	BOMCreated  int    `json:"bom_created"`
	BOMSkipped  int    `json:"bom_skipped"`
	Message     string `json:"message,omitempty"`
	Operator    string `json:"operator,omitempty"`
	CreatedAt   string `json:"created_at"`
}

// handleAdoptionReceipt 返回该候选已有的一条成功采纳，页面刷新后据此重建回执。
func (s *Server) handleAdoptionReceipt(w http.ResponseWriter, r *http.Request, sess *session) {
	if !s.canAdopt(sess) {
		writeErr(w, http.StatusForbidden, "查看采纳回执需要管理员账号")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid id")
		return
	}
	a, err := s.st.SuccessfulAdoption(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if a == nil {
		writeJSON(w, http.StatusOK, map[string]any{"adoption": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"adoption": adoptionReceipt{
		ProductID: a.ProductID, ProductCode: fmt.Sprintf("OPP-%d", a.OpportunityID),
		BOMCreated: a.BOMCreated, BOMSkipped: a.BOMSkipped, Message: a.Message,
		Operator: a.Operator, CreatedAt: a.CreatedAt.UTC().Format(time.RFC3339),
	}})
}

// lockAdoption 把同一候选的写入串行化，挡住双击或两个标签页同时确认造成的重复建号。
func (s *Server) lockAdoption(rawID string) func() {
	value, _ := s.adoptLocks.LoadOrStore(rawID, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// buildAdoptInput 从机会、成本 BOM、选定报价组装采纳输入。
func (s *Server) buildAdoptInput(ctx context.Context, sess *session, rawID string) (reef.AdoptInput, error) {
	var out reef.AdoptInput
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 {
		return out, errors.New("invalid id")
	}
	opp, err := s.st.GetOpportunity(ctx, id)
	if err != nil {
		return out, err
	}
	cost, err := s.st.LatestCost(ctx, id)
	if err != nil {
		return out, err
	}
	if cost == nil {
		return out, errors.New("尚未测算成本，不能采纳")
	}
	quotes, err := s.st.ListQuotes(ctx, id)
	if err != nil {
		return out, err
	}

	// 选定报价的供应商按零件名映射；没有选定报价时供应商留空。
	supplierOf := map[string]string{}
	for _, q := range quotes {
		if q.Selected && strings.TrimSpace(q.SupplierName) != "" {
			supplierOf[q.PartName] = q.SupplierName
		}
	}

	out = reef.AdoptInput{
		OpportunityID: id,
		Code:          fmt.Sprintf("OPP-%d", id),
		Name:          opp.Name,
		Unit:          "台",
	}
	seen := map[string]bool{}
	for _, line := range cost.BOM {
		name := strings.TrimSpace(line.PartName)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out.Parts = append(out.Parts, reef.PartSpec{
			Name: name, Code: fmt.Sprintf("P-%d-%d", id, len(out.Parts)+1),
			Unit: "个", Supplier: supplierOf[name],
		})
		out.Lines = append(out.Lines, reef.BOMLine{
			PartRef: name, Qty: line.Qty, LossRate: line.LossRate, UseMode: line.UseMode,
		})
	}
	if len(out.Lines) == 0 {
		return out, errors.New("成本 BOM 没有可用零件")
	}
	return out, nil
}

func writeAdoptErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not found")
	default:
		writeErr(w, http.StatusBadRequest, err.Error())
	}
}

// canAdopt 是采纳的统一门禁：只读模式与非管理员都在预检阶段就拦住。
func (s *Server) canAdopt(sess *session) bool {
	return !s.cfg.ReadOnly && sess != nil && sess.user.Role == reef.RoleAdmin
}
