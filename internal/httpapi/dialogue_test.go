package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rf-us/zhihai-radar/internal/config"
	"github.com/rf-us/zhihai-radar/internal/service"
	"github.com/rf-us/zhihai-radar/internal/source"
	"github.com/rf-us/zhihai-radar/internal/store"
)

const dialogueURL = "/api/dialogue/sessions"
const coffeeMessage = "想卖便携咖啡机到北美，定价 $50，长期代工，关心认证和售后，想看完整证据链"

func newDialogueTestServer(t *testing.T, src source.Source) (*Server, http.Handler) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "radar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeTestStore(t, st) })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	s := New(config.Config{Source: "fixture"}, st)
	s.analyzer = service.NewAnalyzer(src, st)
	// 固定服务端时钟：报告 PDF 的创建时间来自 s.now()，同一测试里两次导出
	// 若跨秒会得到不同字节，TestDialogueEditAfterDone 会偶发失败。
	s.now = func() time.Time { return now }
	for index, id := range []string{"first", "second"} {
		s.sessions[id] = &session{expires: now.Add(time.Hour),
			dialogueOwner: reefDialogueOwner("test", int64(index+1))}
	}
	return s, s.Handler()
}

func callDialogue(t *testing.T, handler http.Handler, owner, method, path string, body any, want int) dialogueView {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, strings.NewReader(string(data)))
	req.AddCookie(&http.Cookie{Name: cookieName, Value: owner})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s %s: got %d want %d: %s", method, path, rec.Code, want, rec.Body.String())
	}
	var view dialogueView
	if want < 300 && want != 204 {
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
	}
	return view
}

func waitDialogue(t *testing.T, handler http.Handler, path string, ready func(dialogueView) bool) dialogueView {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		view := callDialogue(t, handler, "first", http.MethodGet, path, nil, http.StatusOK)
		if ready(view) {
			return view
		}
		if time.Now().After(deadline) {
			t.Fatalf("did not see expected dialogue state: %+v", view.Analysis)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDialogueResetClearsReadySnapshot(t *testing.T) {
	_, handler := newDialogueTestServer(t, nil)
	view := callDialogue(t, handler, "first", http.MethodPost, dialogueURL, nil, http.StatusOK)
	emptySlots := view.Slots
	path := dialogueURL + "/" + view.ID
	callDialogue(t, handler, "first", http.MethodPost, path+"/reset", dialogueRevision{view.Revision}, http.StatusConflict)
	view = callDialogue(t, handler, "first", http.MethodPost, path+"/turns",
		map[string]any{"revision": view.Revision, "text": coffeeMessage}, http.StatusOK)
	if view.Status != "ready" {
		t.Fatal(view)
	}
	callDialogue(t, handler, "first", http.MethodPost, path+"/next", dialogueRevision{view.Revision}, http.StatusConflict)
	callDialogue(t, handler, "first", http.MethodPost, path+"/reset", dialogueRevision{view.Revision - 1}, http.StatusConflict)
	callDialogue(t, handler, "second", http.MethodPost, path+"/reset", dialogueRevision{view.Revision}, http.StatusNotFound)
	reset := callDialogue(t, handler, "first", http.MethodPost, path+"/reset", dialogueRevision{view.Revision}, http.StatusOK)
	if reset.ID != view.ID || reset.Revision != view.Revision+1 {
		t.Fatal(reset)
	}
	fresh := callDialogue(t, handler, "first", http.MethodGet, path, nil, http.StatusOK)
	if fresh.Status != "collecting" || fresh.Messages == nil || len(fresh.Messages) != 0 ||
		!maps.Equal(fresh.Slots, emptySlots) || fresh.Analysis != nil || fresh.OpportunityID != 0 {
		t.Fatal(fresh)
	}
}

func TestDialogueHTTPRoundTripAndOwnership(t *testing.T) {
	fixture, err := source.LoadFixtureDir("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	s, handler := newDialogueTestServer(t, fixture)
	view := callDialogue(t, handler, "first", http.MethodPost, dialogueURL, nil, http.StatusOK)
	path := dialogueURL + "/" + view.ID
	callDialogue(t, handler, "second", http.MethodGet, path, nil, http.StatusNotFound)
	callDialogue(t, handler, "second", http.MethodPost, path+"/analyze", dialogueRevision{view.Revision}, http.StatusNotFound)
	for index, text := range []string{"想看便携咖啡机", "北美", "$50", "长期代工", "今天 28 号天气怎么样"} {
		view = callDialogue(t, handler, "first", http.MethodPost, path+"/turns",
			map[string]any{"revision": view.Revision, "text": text}, http.StatusOK)
		want := "collecting"
		if index >= 3 {
			want = "ready"
		}
		if view.Status != want {
			t.Fatalf("turn %d: %+v", index+1, view)
		}
	}
	if view.Messages[9].Kind != "refused" {
		t.Fatal(view.Messages[9])
	}

	for slot, value := range map[string]string{
		"direction": "便携咖啡机", "market": "eu", "price": "usd_80_150",
		"supply": "own", "concerns": "certification,aftersales", "depth": "full",
	} {
		view = callDialogue(t, handler, "first", http.MethodPut, path+"/slots/"+slot,
			map[string]any{"revision": view.Revision, "value": value}, http.StatusOK)
		if view.Slots[slot] != value {
			t.Fatalf("%s=%q", slot, view.Slots[slot])
		}
	}
	callDialogue(t, handler, "first", http.MethodPut, path+"/slots/market",
		map[string]any{"revision": view.Revision, "value": "unknown"}, http.StatusBadRequest)
	resumed := callDialogue(t, handler, "first", http.MethodGet, path, nil, http.StatusOK)
	if resumed.Revision != view.Revision || resumed.Slots["market"] != "eu" || len(resumed.Messages) != 16 {
		t.Fatalf("unexpected restoration: %+v", resumed)
	}
	var starts sync.WaitGroup
	statuses := make(chan int, 2)
	for range 2 {
		starts.Go(func() {
			req := httptest.NewRequest(http.MethodPost, path+"/analyze",
				strings.NewReader(fmt.Sprintf(`{"revision":%d}`, view.Revision)))
			req.AddCookie(&http.Cookie{Name: cookieName, Value: "first"})
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			statuses <- response.Code
		})
	}
	starts.Wait()
	first, second := <-statuses, <-statuses
	if min(first, second) != http.StatusAccepted || max(first, second) != http.StatusConflict {
		t.Fatalf("concurrent start: got HTTP %d and %d", first, second)
	}
	view = waitDialogue(t, handler, path, func(view dialogueView) bool { return view.Status == "done" })
	detail, err := s.analyzer.Get(context.Background(), view.OpportunityID)
	if err != nil {
		t.Fatal(err)
	}
	analysis := detail.Opportunity.Analysis
	if detail.Opportunity.Keyword != "便携咖啡机" || detail.Opportunity.Category != "家居小家电" ||
		analysis.Plan.Market != "eu" || analysis.Plan.Depth != "full" || len(analysis.Plan.Sections) != 2 ||
		analysis.Mode != "fixture" || len(analysis.Sources) != 4 || len(detail.Evidence) == 0 {
		t.Fatalf("unexpected saved analysis: %+v / %+v", detail, analysis)
	}
	for name, result := range analysis.Sources {
		if result.Status != "succeeded" {
			t.Fatalf("%s: %+v", name, result)
		}
	}
}

type interruptedSource struct {
	source.Unavailable
	hotStarted chan struct{}
	hotExited  chan struct{}
	failing    bool
}

func (src interruptedSource) SearchZhihu(context.Context, string, int) ([]source.Post, error) {
	return nil, source.ErrQuotaExhausted
}

func (src interruptedSource) SearchGlobal(context.Context, string, int) ([]source.Post, error) {
	return nil, source.ErrRateLimited
}

func (src interruptedSource) Hot(ctx context.Context, _ int) ([]source.Post, error) {
	if src.failing {
		return nil, nil
	}
	close(src.hotStarted)
	<-ctx.Done()
	close(src.hotExited)
	return nil, ctx.Err()
}

func TestDialogueCancelFailureAndRetry(t *testing.T) {
	src := interruptedSource{hotStarted: make(chan struct{}), hotExited: make(chan struct{})}
	s, handler := newDialogueTestServer(t, src)
	s.limiter.sessionWindow = 0
	view := callDialogue(t, handler, "first", http.MethodPost, dialogueURL, nil, http.StatusOK)
	path := dialogueURL + "/" + view.ID
	view = callDialogue(t, handler, "first", http.MethodPost, path+"/turns",
		map[string]any{"revision": view.Revision, "text": coffeeMessage}, http.StatusOK)
	if view.Status != "ready" || len(view.Messages[1].Changed) != 6 {
		t.Fatal(view)
	}
	view = callDialogue(t, handler, "first", http.MethodPost, path+"/analyze", dialogueRevision{view.Revision}, http.StatusAccepted)
	select {
	case <-src.hotStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("analysis never called Hot")
	}
	waitDialogue(t, handler, path, func(view dialogueView) bool {
		return view.Analysis.Sources[service.Hot].Status == "running" &&
			view.Analysis.Sources[service.GlobalSearch].Reason == "上游限流"
	})
	view = callDialogue(t, handler, "first", http.MethodPost, path+"/cancel", dialogueRevision{view.Revision}, http.StatusOK)
	if view.Status != "ready" || view.Analysis.Status != "canceled" || view.Analysis.Sources[service.Hot].Status != "canceled" {
		t.Fatal(view)
	}
	select {
	case <-src.hotExited:
	case <-time.After(3 * time.Second):
		t.Fatal("source did not receive cancellation")
	}
	s.analyzer = service.NewAnalyzer(interruptedSource{failing: true}, s.st)
	callDialogue(t, handler, "first", http.MethodPost, path+"/analyze", dialogueRevision{view.Revision}, http.StatusAccepted)
	view = waitDialogue(t, handler, path, func(view dialogueView) bool { return view.Analysis.Status == "failed" })
	if view.Status != "ready" || view.OpportunityID != 0 || view.Analysis.Sources[service.ZhihuSearch].Reason != "配额耗尽" {
		t.Fatal(view)
	}
	fixture, err := source.LoadFixtureDir("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	s.analyzer = service.NewAnalyzer(fixture, s.st)
	if _, err := s.st.DB().Exec(`CREATE TRIGGER reject_evidence BEFORE INSERT ON opportunity_evidence
		BEGIN SELECT RAISE(ABORT, 'injected evidence write failure'); END`); err != nil {
		t.Fatal(err)
	}
	callDialogue(t, handler, "first", http.MethodPost, path+"/analyze", dialogueRevision{view.Revision}, http.StatusAccepted)
	view = waitDialogue(t, handler, path, func(view dialogueView) bool { return view.Analysis.Status == "failed" })
	if view.Analysis.Error != "保存分析结果失败，请重试" || view.OpportunityID != 0 {
		t.Fatal(view.Analysis)
	}
	if rows, err := s.st.ListOpportunities(context.Background(), 10); err != nil || len(rows) != 0 {
		t.Fatalf("partial opportunity after rollback: %+v %v", rows, err)
	}
	if _, err := s.st.DB().Exec(`DROP TRIGGER reject_evidence`); err != nil {
		t.Fatal(err)
	}
	callDialogue(t, handler, "first", http.MethodPost, path+"/analyze", dialogueRevision{view.Revision}, http.StatusAccepted)
	view = waitDialogue(t, handler, path, func(view dialogueView) bool { return view.Status == "done" })
	opportunities, err := s.st.ListOpportunities(context.Background(), 10)
	if err != nil || len(opportunities) != 1 || opportunities[0].ID != view.OpportunityID {
		t.Fatalf("expected exactly one committed opportunity: %+v %v", opportunities, err)
	}
	callDialogue(t, handler, "first", http.MethodPost, path+"/cancel", dialogueRevision{view.Revision - 1}, http.StatusOK)
	callDialogue(t, handler, "first", http.MethodPost, path+"/analyze", dialogueRevision{view.Revision}, http.StatusConflict)
	callDialogue(t, handler, "first", http.MethodPost, path+"/reset", dialogueRevision{view.Revision}, http.StatusConflict)
	path = fmt.Sprintf("%s/%s/next", dialogueURL, view.ID)
	next := callDialogue(t, handler, "first", http.MethodPost, path, dialogueRevision{view.Revision}, http.StatusCreated)
	if next.ID == view.ID || next.Status != "collecting" {
		t.Fatal(next)
	}
	previous := callDialogue(t, handler, "first", http.MethodGet, dialogueURL+"/"+view.ID, nil, http.StatusOK)
	if !reflect.DeepEqual(view, previous) {
		t.Fatal("creating a fresh conversation changed the previous result")
	}
}

func TestDialogueHistoryAfterRestart(t *testing.T) {
	s, handler := newDialogueTestServer(t, nil)
	first := callDialogue(t, handler, "first", http.MethodPost, dialogueURL, nil, http.StatusOK)
	firstPath := dialogueURL + "/" + first.ID
	first = callDialogue(t, handler, "first", http.MethodPost, firstPath+"/turns",
		map[string]any{"revision": first.Revision, "text": coffeeMessage}, http.StatusOK)
	now := s.now().Add(time.Second)
	s.now = func() time.Time { return now }
	second := callDialogue(t, handler, "first", http.MethodPost, dialogueURL, nil, http.StatusOK)
	secondPath := dialogueURL + "/" + second.ID
	second = callDialogue(t, handler, "first", http.MethodPut, secondPath+"/draft",
		map[string]any{"revision": second.Revision, "text": "折叠露营灯草稿"}, http.StatusOK)
	empty := callDialogue(t, handler, "first", http.MethodPost, dialogueURL, nil, http.StatusOK)
	if duplicate := callDialogue(t, handler, "first", http.MethodPost, dialogueURL, nil, http.StatusOK); duplicate.ID != empty.ID {
		t.Fatal("empty dialogues accumulated")
	}

	restarted := New(config.Config{}, s.st)
	restarted.sessions["new-cookie"] = s.sessions["first"]
	restarted.sessions["second"] = s.sessions["second"]
	handler = restarted.Handler()
	got := callDialogue(t, handler, "new-cookie", http.MethodGet, firstPath, nil, http.StatusOK)
	if !reflect.DeepEqual(got, first) {
		t.Fatal("first dialogue lost after restart")
	}
	got = callDialogue(t, handler, "new-cookie", http.MethodGet, secondPath, nil, http.StatusOK)
	if !reflect.DeepEqual(got, second) {
		t.Fatal("second dialogue draft lost after restart")
	}
	for _, test := range []struct {
		cookie string
		want   []string
	}{{"new-cookie", []string{second.ID, first.ID}}, {"second", []string{}}} {
		req := httptest.NewRequest(http.MethodGet, dialogueURL, nil)
		req.AddCookie(&http.Cookie{Name: cookieName, Value: test.cookie})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var summaries []store.DialogueSummary
		if err := json.Unmarshal(rec.Body.Bytes(), &summaries); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("list: %s %v", rec.Body, err)
		}
		ids := make([]string, 0, len(summaries))
		for _, summary := range summaries {
			ids = append(ids, summary.ID)
		}
		if !reflect.DeepEqual(ids, test.want) {
			t.Fatalf("list: got %v, want %v", ids, test.want)
		}
	}
	callDialogue(t, handler, "second", http.MethodGet, secondPath, nil, http.StatusNotFound)
	callDialogue(t, handler, "second", http.MethodPut, secondPath+"/draft",
		map[string]any{"revision": second.Revision, "text": "覆盖"}, http.StatusNotFound)
}

// issue #58：分析完成后允许改选品条件——退回 ready、保留历史与机会，可直接重新分析。
func TestDialogueEditAfterDone(t *testing.T) {
	fixture, err := source.LoadFixtureDir("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	s, handler := newDialogueTestServer(t, fixture)
	now := time.Now().Truncate(time.Second)
	s.now = func() time.Time { return now }
	s.limiter.sessionWindow = 0
	view := callDialogue(t, handler, "first", http.MethodPost, dialogueURL, nil, http.StatusOK)
	path := dialogueURL + "/" + view.ID
	view = callDialogue(t, handler, "first", http.MethodPost, path+"/turns",
		map[string]any{"revision": view.Revision, "text": coffeeMessage}, http.StatusOK)
	if view.Status != "ready" {
		t.Fatalf("expected ready, got %s", view.Status)
	}
	msgCount := len(view.Messages)

	view = callDialogue(t, handler, "first", http.MethodPost, path+"/analyze",
		dialogueRevision{view.Revision}, http.StatusAccepted)
	view = waitDialogue(t, handler, path, func(v dialogueView) bool { return v.Status == "done" })
	if view.Status != "done" {
		t.Fatalf("analysis not done: %s", view.Status)
	}
	opportunityID := view.OpportunityID
	opportunityPath := fmt.Sprintf("/api/opportunities/%d", opportunityID)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: cookieName, Value: "first"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		return rec
	}
	request(http.MethodPost, opportunityPath+"/cost", `{"bom":[{"part_name":"泵","qty":1,"unit_price":70}],"target_price":300}`)
	supplier := request(http.MethodPost, "/api/suppliers", `{"name":"咖啡机代工厂"}`)
	var supplierRow struct{ ID int64 }
	if err := json.Unmarshal(supplier.Body.Bytes(), &supplierRow); err != nil {
		t.Fatal(err)
	}
	quote := request(http.MethodPost, opportunityPath+"/quotes", fmt.Sprintf(`{"supplier_id":%d,"part_name":"泵","unit_price":70,"moq":100}`, supplierRow.ID))
	var quoteRow struct{ ID int64 }
	if err := json.Unmarshal(quote.Body.Bytes(), &quoteRow); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPost, fmt.Sprintf("%s/quotes/%d/select", opportunityPath, quoteRow.ID), "")
	oldCost := request(http.MethodGet, opportunityPath+"/cost", "").Body.String()
	oldQuotes := request(http.MethodGet, opportunityPath+"/quotes", "").Body.String()
	oldReport := request(http.MethodGet, opportunityPath+"/report", "")
	if !bytes.HasPrefix(oldReport.Body.Bytes(), []byte("%PDF-")) || !strings.Contains(oldQuotes, `"selected":true`) {
		t.Fatal("expected a PDF and selected quote for the original opportunity")
	}

	// 值没变（只点保存）不应丢结果：仍保持 done。
	same := callDialogue(t, handler, "first", http.MethodPut, path+"/slots/market",
		map[string]any{"revision": view.Revision, "value": "na"}, http.StatusOK)
	expected := view
	expected.Revision++
	if !reflect.DeepEqual(same, expected) {
		t.Fatalf("no-op save should keep done: %+v", same)
	}
	view = same

	// done 阶段改槽位：应退回 ready，保留消息与 opportunity_id，且 revision 前进。
	edited := callDialogue(t, handler, "first", http.MethodPut, path+"/slots/market",
		map[string]any{"revision": view.Revision, "value": "jp"}, http.StatusOK)
	if edited.Status != "ready" || edited.Analysis != nil {
		t.Fatalf("expected ready with cleared analysis after edit: %+v", edited)
	}
	if edited.Slots["market"] != "jp" {
		t.Fatalf("slot not updated: %+v", edited.Slots)
	}
	if len(edited.Messages) <= msgCount {
		t.Fatalf("history lost: before=%d after=%d", msgCount, len(edited.Messages))
	}
	if edited.OpportunityID != opportunityID {
		t.Fatalf("opportunity id changed: %d -> %d", opportunityID, edited.OpportunityID)
	}
	if edited.Revision <= view.Revision {
		t.Fatalf("revision not advanced: %d -> %d", view.Revision, edited.Revision)
	}

	// 旧 revision 必须被拒（并发保护仍生效）。
	callDialogue(t, handler, "first", http.MethodPut, path+"/slots/market",
		map[string]any{"revision": view.Revision, "value": "eu"}, http.StatusConflict)

	cleared := callDialogue(t, handler, "first", http.MethodPut, path+"/slots/price",
		map[string]any{"revision": edited.Revision, "value": ""}, http.StatusOK)
	if cleared.Status != "collecting" || cleared.OpportunityID != opportunityID ||
		cleared.Messages[len(cleared.Messages)-1].Changed[0] != "目标零售价=已清空" {
		t.Fatalf("required slot was not visibly cleared: %+v", cleared)
	}
	callDialogue(t, handler, "first", http.MethodPost, path+"/analyze", dialogueRevision{cleared.Revision}, http.StatusConflict)
	edited = callDialogue(t, handler, "first", http.MethodPut, path+"/slots/price",
		map[string]any{"revision": cleared.Revision, "value": view.Slots["price"]}, http.StatusOK)
	restored := callDialogue(t, handler, "first", http.MethodGet, path, nil, http.StatusOK)
	if !reflect.DeepEqual(edited, restored) {
		t.Fatalf("read after edit changed the snapshot: %+v", restored)
	}

	// 改完可直接重新分析，不必 reset。
	view = callDialogue(t, handler, "first", http.MethodPost, path+"/analyze",
		dialogueRevision{edited.Revision}, http.StatusAccepted)
	if view.Status != "analyzing" {
		t.Fatalf("re-analyze not started: %+v", view)
	}
	view = waitDialogue(t, handler, path, func(v dialogueView) bool { return v.Status == "done" })
	if view.OpportunityID <= 0 || view.OpportunityID == opportunityID {
		t.Fatalf("expected a new active opportunity: %+v", view)
	}
	newOpportunity, err := s.st.GetOpportunity(context.Background(), view.OpportunityID)
	if err != nil || newOpportunity.Analysis == nil || newOpportunity.Analysis.Plan == nil ||
		newOpportunity.Analysis.Plan.Market != "jp" {
		t.Fatalf("expected persisted Japanese market plan: %+v %v", newOpportunity, err)
	}
	for _, id := range []int64{opportunityID, view.OpportunityID} {
		linked := request(http.MethodGet, fmt.Sprintf("/api/dialogue/opportunities/%d", id), "")
		var result reportDialogueView
		if err := json.Unmarshal(linked.Body.Bytes(), &result); err != nil || result.Dialogue == nil || result.Dialogue.ID != view.ID {
			t.Fatalf("report %d failed to resolve to its original dialogue: %s", id, linked.Body)
		}
		callDialogue(t, handler, "second", http.MethodPost, fmt.Sprintf("/api/dialogue/opportunities/%d", id), nil, http.StatusNotFound)
	}
	newPath := fmt.Sprintf("/api/opportunities/%d", view.OpportunityID)
	if request(http.MethodGet, newPath+"/cost", "").Body.String() != "{\"cost\":null}\n" ||
		strings.Contains(request(http.MethodGet, newPath+"/quotes", "").Body.String(), `"supplier_id"`) {
		t.Fatal("new opportunity inherited cost or quotes")
	}
	if request(http.MethodGet, opportunityPath+"/cost", "").Body.String() != oldCost ||
		request(http.MethodGet, opportunityPath+"/quotes", "").Body.String() != oldQuotes ||
		!bytes.Equal(request(http.MethodGet, opportunityPath+"/report", "").Body.Bytes(), oldReport.Body.Bytes()) {
		t.Fatal("original opportunity cost, selected quote or report changed")
	}
}
