package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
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
	id, err := adoptionID(r)
	if err != nil {
		writeAdoptErr(w, err)
		return
	}
	in, err := s.buildAdoptInput(r.Context(), id)
	if err != nil {
		writeAdoptErr(w, err)
		return
	}
	if err := s.checkReefDatabase(r.Context(), sess.reefDatabaseID); err != nil {
		writeReefErr(w, err)
		return
	}
	pending, err := s.st.PendingAdoption(r.Context(), id, sess.reefDatabaseID)
	if err != nil {
		writeServerErr(w, err)
		return
	}
	if pending != nil {
		in.ReceiptKey = adoptionKey(pending.Message, in)
	}
	var out reef.AdoptPreview
	err = s.retryReef(sess, func() error {
		var callErr error
		out, callErr = s.reef.AdoptPreview(r.Context(), s.reefToken(sess), in)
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
	id, err := adoptionID(r)
	if err != nil {
		writeAdoptErr(w, err)
		return
	}
	lock := &s.adoptLocks[id%int64(len(s.adoptLocks))]
	lock.Lock()
	defer lock.Unlock()
	if r.Context().Err() != nil {
		return
	}
	previous, err := s.st.SuccessfulAdoption(r.Context(), id, sess.reefDatabaseID)
	if err != nil {
		writeServerErr(w, err)
		return
	}
	if previous != nil {
		if err := s.checkReefDatabase(r.Context(), sess.reefDatabaseID); err != nil {
			writeReefErr(w, err)
			return
		}
		writeAdoptResult(w, reef.AdoptResult{
			Status: reef.StatusExists, ProductID: previous.ProductID, ProductCode: fmt.Sprintf("OPP-%d", id),
			BOMCreated: previous.BOMCreated, BOMSkipped: previous.BOMSkipped,
			Message: "此前已写入，未重复创建",
		}, previous)
		return
	}
	in, err := s.buildAdoptInput(r.Context(), id)
	if err != nil {
		writeAdoptErr(w, err)
		return
	}
	if err := s.checkReefDatabase(r.Context(), sess.reefDatabaseID); err != nil {
		writeReefErr(w, err)
		return
	}
	recoverOnly := r.URL.Query().Get("recover") == "1"
	pending, err := s.st.PendingAdoption(r.Context(), id, sess.reefDatabaseID)
	if err != nil {
		writeServerErr(w, err)
		return
	}
	if pending == nil {
		if recoverOnly {
			writeErr(w, http.StatusConflict, "未找到能够核对的导入尝试")
			return
		}
		nonce, err := newSessionID()
		if err != nil {
			writeServerErr(w, err)
			return
		}
		pending = &store.Adoption{
			OpportunityID: id, ReefBase: s.cfg.ReefBase, ReefDatabaseID: sess.reefDatabaseID,
			Status: "pending", Message: nonce, Operator: operatorOf(sess),
		}
		if err := s.st.SaveAdoption(r.Context(), pending); err != nil {
			writeServerErr(w, err)
			return
		}
	}
	in.ReceiptKey = adoptionKey(pending.Message, in)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Minute)
	defer cancel()
	var res reef.AdoptResult
	callErr := s.retryReef(sess, func() error {
		var callErr error
		token := s.reefToken(sess)
		if recoverOnly {
			res = reef.AdoptResult{Status: reef.StatusExists, ProductCode: in.Code}
		} else {
			res, callErr = s.reef.Adopt(ctx, token, in)
		}
		if res.Status == reef.StatusExists {
			return s.reef.RecoverAdoption(ctx, token, in, &res)
		}
		return callErr
	})
	if res.Status == reef.StatusExists && callErr != nil {
		res.Status = "needs_review"
		res.Message = "导入完整度待核对：" + callErr.Error()
	}
	receipt := &store.Adoption{
		OpportunityID: in.OpportunityID, ReefBase: s.cfg.ReefBase,
		ReefDatabaseID: sess.reefDatabaseID,
		ProductID:      res.ProductID, BOMCreated: res.BOMCreated, BOMSkipped: res.BOMSkipped,
		Status: res.Status, Message: res.Message, Operator: operatorOf(sess),
		CreatedAt: time.Now().UTC(),
	}
	success := res.Status == reef.StatusOK || res.Status == reef.StatusExists
	saveCtx, stopSaving := context.WithTimeout(context.WithoutCancel(r.Context()), 8*time.Second)
	defer stopSaving()
	if success {
		receipt.Status = reef.StatusOK
		if err := s.checkReefDatabase(saveCtx, sess.reefDatabaseID); err != nil {
			writeReefErr(w, err)
			return
		}
	}
	if err := s.st.SaveAdoption(saveCtx, receipt); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "暂未保存导入回执，请重新预检并核对 ERP")
		return
	}
	if !success {
		receipt = nil
	}
	writeAdoptResult(w, res, receipt)
}

func adoptionKey(nonce string, in reef.AdoptInput) string {
	payload, _ := json.Marshal(in)
	hash := sha256.Sum256(payload)
	return fmt.Sprintf("%.32s-%x", nonce, hash[:16])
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
	id, err := adoptionID(r)
	if err != nil {
		writeAdoptErr(w, err)
		return
	}
	if err := s.checkReefDatabase(r.Context(), sess.reefDatabaseID); err != nil {
		writeReefErr(w, err)
		return
	}
	a, err := s.st.SuccessfulAdoption(r.Context(), id, sess.reefDatabaseID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if a == nil {
		writeJSON(w, http.StatusOK, map[string]any{"adoption": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"adoption": receiptView(a)})
}

func receiptView(a *store.Adoption) adoptionReceipt {
	return adoptionReceipt{
		ProductID: a.ProductID, ProductCode: fmt.Sprintf("OPP-%d", a.OpportunityID),
		BOMCreated: a.BOMCreated, BOMSkipped: a.BOMSkipped, Message: a.Message,
		Operator: a.Operator, CreatedAt: a.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func writeAdoptResult(w http.ResponseWriter, res reef.AdoptResult, receipt *store.Adoption) {
	out := struct {
		reef.AdoptResult
		Adoption *adoptionReceipt `json:"adoption,omitempty"`
	}{AdoptResult: res}
	if receipt != nil {
		view := receiptView(receipt)
		out.Adoption = &view
	}
	writeJSON(w, http.StatusOK, out)
}

func adoptionID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}

// buildAdoptInput 从机会、成本 BOM、选定报价组装采纳输入。
func (s *Server) buildAdoptInput(ctx context.Context, id int64) (reef.AdoptInput, error) {
	var out reef.AdoptInput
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
