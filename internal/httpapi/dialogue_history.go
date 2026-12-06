package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rf-us/zhihai-radar/internal/dialogue"
	"github.com/rf-us/zhihai-radar/internal/store"
)

func reefDialogueOwner(databaseID string, id int64) string {
	if databaseID == "" || id <= 0 {
		return ""
	}
	return "reef-db:" + databaseID + ":" + strconv.FormatInt(id, 10)
}

func zhihuDialogueOwner(id int64) string {
	if id <= 0 {
		return ""
	}
	return "zhihu:" + strconv.FormatInt(id, 10)
}

type savedDialogue struct {
	dialogueView
	Category string `json:"category,omitempty"`
}

func (conversation *dialogueSession) record(view dialogueView, now time.Time) (store.DialogueRecord, error) {
	title := view.Slots["direction"]
	if title == "" {
		for _, message := range view.Messages {
			if message.Kind == "user" {
				title = message.Text
				break
			}
		}
	}
	if title == "" {
		title = view.Draft
	}
	if strings.TrimSpace(title) == "" && (len(view.Messages) != 0 || view.OpportunityID != 0) {
		title = "选品条件"
	}
	title = strings.Join(strings.Fields(title), " ")
	if chars := []rune(title); len(chars) > 36 {
		title = string(chars[:36]) + "…"
	}
	view.Questions = nil
	raw, err := json.Marshal(savedDialogue{dialogueView: view, Category: conversation.inputs.Category()})
	return store.DialogueRecord{ID: view.ID, Owner: conversation.owner, Title: title, UpdatedAt: now, Snapshot: raw}, err
}

func (s *Server) saveDialogue(ctx context.Context, conversation *dialogueSession) error {
	record, err := conversation.record(conversation.view, s.now())
	if err != nil {
		return err
	}
	conversation.updatedAt = record.UpdatedAt
	if record.Title == "" {
		return s.st.ResetDialogue(ctx, record)
	}
	return s.st.SaveDialogue(ctx, record)
}

func (s *Server) writeSavedDialogue(w http.ResponseWriter, r *http.Request, conversation *dialogueSession) {
	if err := s.saveDialogue(r.Context(), conversation); err != nil {
		writeServerErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conversation.view)
}

func (s *Server) restoreDialogue(ctx context.Context, record store.DialogueRecord) (*dialogueSession, error) {
	if running := s.runningDialogues[record.ID]; running != nil {
		return running, nil
	}
	var saved savedDialogue
	if err := json.Unmarshal(record.Snapshot, &saved); err != nil {
		return nil, err
	}
	saved.Questions = dialogue.Questions()
	conversation := &dialogueSession{
		owner: record.Owner, view: saved.dialogueView, inputs: dialogue.Restore(saved.Slots, saved.Category),
		updatedAt: record.UpdatedAt,
	}
	if conversation.view.Status == "analyzing" {
		conversation.interrupt("failed", "服务重启中断了分析，请重试")
		if err := s.saveDialogue(ctx, conversation); err != nil {
			return nil, err
		}
	}
	return conversation, nil
}

func (s *Server) emptyDialogue(ctx context.Context, owner string) (*dialogueSession, error) {
	record, err := s.st.EmptyDialogue(ctx, owner)
	if err == nil {
		return s.restoreDialogue(ctx, record)
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	conversation, err := newDialogue(owner)
	if err != nil {
		return nil, err
	}
	return conversation, s.saveDialogue(ctx, conversation)
}

func dialogueOwner(w http.ResponseWriter, sess *session) string {
	w.Header().Set("Cache-Control", "no-store")
	if sess.dialogueOwner == "" {
		writeErr(w, http.StatusForbidden, "当前账号缺少可识别的身份")
	}
	return sess.dialogueOwner
}

func (s *Server) openDialogue(w http.ResponseWriter, r *http.Request, sess *session) {
	owner := dialogueOwner(w, sess)
	if owner == "" {
		return
	}
	s.dialogueMu.Lock()
	defer s.dialogueMu.Unlock()
	conversation, err := s.emptyDialogue(r.Context(), owner)
	if err != nil {
		writeServerErr(w, err)
		return
	}
	s.readDialogue(w, r, conversation)
}

func (s *Server) withDialogue(next func(http.ResponseWriter, *http.Request, *dialogueSession)) func(http.ResponseWriter, *http.Request, *session) {
	return func(w http.ResponseWriter, r *http.Request, sess *session) {
		owner := dialogueOwner(w, sess)
		if owner == "" {
			return
		}
		if r.Method != http.MethodGet {
			raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 12<<10))
			if err != nil {
				writeErr(w, http.StatusBadRequest, "无法读取对话请求")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
		}
		s.dialogueMu.Lock()
		defer s.dialogueMu.Unlock()
		record, err := s.st.GetDialogue(r.Context(), owner, r.PathValue("id"))
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "找不到该对话")
			return
		}
		if err == nil {
			var conversation *dialogueSession
			conversation, err = s.restoreDialogue(r.Context(), record)
			if err == nil {
				next(w, r, conversation)
				return
			}
		}
		writeServerErr(w, err)
	}
}

func (s *Server) listDialogues(w http.ResponseWriter, r *http.Request, sess *session) {
	owner := dialogueOwner(w, sess)
	if owner == "" {
		return
	}
	s.dialogueMu.Lock()
	defer s.dialogueMu.Unlock()
	records, err := s.st.ListDialogues(r.Context(), owner)
	if err != nil {
		writeServerErr(w, err)
		return
	}
	for index, summary := range records {
		if summary.Status != "analyzing" || s.runningDialogues[summary.ID] != nil {
			continue
		}
		record, err := s.st.GetDialogue(r.Context(), owner, summary.ID)
		if err != nil {
			writeServerErr(w, err)
			return
		}
		conversation, err := s.restoreDialogue(r.Context(), record)
		if err != nil {
			writeServerErr(w, err)
			return
		}
		records[index].Status = conversation.view.Status
		records[index].UpdatedAt = conversation.updatedAt
	}
	sort.SliceStable(records, func(left, right int) bool {
		return records[left].UpdatedAt.After(records[right].UpdatedAt)
	})
	writeJSON(w, http.StatusOK, records)
}

func (s *Server) draftDialogue(w http.ResponseWriter, r *http.Request, conversation *dialogueSession) {
	var body struct {
		dialogueRevision
		Text string `json:"text"`
	}
	if !decodeDialogue(w, r, &body) {
		return
	}
	if utf8.RuneCountInString(body.Text) > 1000 {
		writeErr(w, http.StatusBadRequest, "草稿最多 1000 个字符")
		return
	}
	if !conversation.checkRevision(w, body.Revision) {
		return
	}
	if conversation.view.Status != "collecting" && conversation.view.Status != "ready" {
		writeErr(w, http.StatusConflict, "当前无法保存草稿")
		return
	}
	if strings.TrimSpace(body.Text) == "" {
		body.Text = ""
	}
	if conversation.view.Draft == body.Text {
		s.readDialogue(w, r, conversation)
		return
	}
	conversation.view.Draft = body.Text
	conversation.view.Revision++
	s.writeSavedDialogue(w, r, conversation)
}

type reportDialogueView struct {
	Dialogue    *dialogueView `json:"dialogue,omitempty"`
	CanContinue bool          `json:"can_continue"`
}

func (s *Server) reportDialogue(w http.ResponseWriter, r *http.Request, sess *session) {
	owner := dialogueOwner(w, sess)
	if owner == "" {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的机会编号")
		return
	}
	s.dialogueMu.Lock()
	defer s.dialogueMu.Unlock()
	result, err := s.findReportDialogue(r.Context(), owner, id, r.Method == http.MethodPost)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, http.StatusNotFound, "找不到该报告对应的对话")
	case err != nil:
		writeServerErr(w, err)
	default:
		writeJSON(w, http.StatusOK, result)
	}
}

func (s *Server) findReportDialogue(ctx context.Context, owner string, id int64, create bool) (reportDialogueView, error) {
	record, err := s.st.DialogueForOpportunity(ctx, owner, id)
	if err == nil {
		conversation, err := s.restoreDialogue(ctx, record)
		if err != nil {
			return reportDialogueView{}, err
		}
		return reportDialogueView{Dialogue: &conversation.view}, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return reportDialogueView{}, err
	}
	linked, err := s.st.IsDialogueOpportunity(ctx, id)
	if err != nil {
		return reportDialogueView{}, err
	}
	if linked {
		return reportDialogueView{}, store.ErrNotFound
	}
	opportunity, err := s.st.GetOpportunity(ctx, id)
	if err != nil {
		return reportDialogueView{}, err
	}
	conversation, err := legacyDialogue(owner, opportunity)
	if err != nil || conversation == nil {
		return reportDialogueView{}, err
	}
	if !create {
		return reportDialogueView{CanContinue: true}, nil
	}
	record, err = conversation.record(conversation.view, s.now())
	if err == nil {
		err = s.st.ContinueLegacyDialogue(ctx, record, id)
	}
	return reportDialogueView{Dialogue: &conversation.view}, err
}

func legacyDialogue(owner string, opportunity *store.Opportunity) (*dialogueSession, error) {
	if opportunity.Analysis == nil || opportunity.Analysis.Plan == nil {
		return nil, nil
	}
	plan := opportunity.Analysis.Plan
	answers := dialogue.Answers{
		"direction": plan.Keyword, "market": plan.Market, "supply": plan.SupplyBase,
		"concerns": strings.Join(plan.Concerns, ","), "depth": plan.Depth,
	}
	var inputs dialogue.Session
	for _, question := range dialogue.Questions() {
		if question.Key == "price" {
			for _, option := range question.Options {
				if option.PriceUSD != nil && plan.TargetUSD != nil && *option.PriceUSD == *plan.TargetUSD {
					answers["price"] = option.Value
					break
				}
			}
		}
		if err := inputs.Update(question.Key, answers[question.Key]); err != nil {
			return nil, nil
		}
	}
	inputs = dialogue.Restore(inputs.Answers(), plan.Category)
	if inputs.Reply().Kind != dialogue.KindReady {
		return nil, nil
	}
	conversation, err := newDialogue(owner)
	if err != nil {
		return nil, err
	}
	conversation.inputs = inputs
	conversation.view.Slots = inputs.Answers()
	conversation.view.Legacy = true
	conversation.view.Status = "ready"
	conversation.view.OpportunityID = opportunity.ID
	return conversation, nil
}
