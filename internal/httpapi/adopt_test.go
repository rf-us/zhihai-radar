package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rf-us/zhihai-radar/internal/config"
	"github.com/rf-us/zhihai-radar/internal/domain"
	"github.com/rf-us/zhihai-radar/internal/reef"
	"github.com/rf-us/zhihai-radar/internal/store"
	"github.com/rf-us/zhihai-radar/internal/supply"
)

func TestBuildAdoptInputMapsSupplierAndBOM(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "radar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer closeTestStore(t, st)
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := New(config.Config{Source: "fixture"}, st)
	ctx := context.Background()
	o := &store.Opportunity{Keyword: "咖啡机", Name: "便携咖啡机", Scores: domain.Scores{Demand: 80}}
	if err := st.CreateOpportunity(ctx, o); err != nil {
		t.Fatal(err)
	}

	// BOM 两行：外壳、滤网
	bom := []domain.CostLine{
		{PartName: "外壳", Qty: 2, UnitPrice: 40, LossRate: 5},
		{PartName: "滤网", Qty: 1, UnitPrice: 12, UseMode: 0},
	}
	target := 200.0
	cb, _ := domain.EstimateCost(bom, &target, nil)
	if err := st.SaveCost(ctx, o.ID, bom, cb); err != nil {
		t.Fatal(err)
	}

	// 选定供应商：只给"外壳"写供应商
	sup, _ := st.CreateSupplier(ctx, supply.Supplier{Name: "甲供应商"})
	q, _ := st.CreateQuote(ctx, supply.Quote{
		OpportunityID: o.ID, SupplierID: sup.ID, PartName: "外壳",
		UnitPrice: 40, Currency: "CNY", MOQ: 1,
	})
	if err := st.SelectQuote(ctx, o.ID, q.ID); err != nil {
		t.Fatal(err)
	}

	in, err := s.buildAdoptInput(ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Parts) != 2 || len(in.Lines) != 2 {
		t.Fatalf("零件/BOM 行数不对：%+v", in)
	}
	if in.Parts[0].Supplier == "" {
		t.Fatal("选定报价的供应商应写入零件")
	}
	if in.Lines[0].PartRef != "外壳" || in.Lines[0].Qty != 2 {
		t.Fatalf("BOM 行映射错误：%+v", in.Lines[0])
	}
}

func TestAdoptionPersistsAfterDisconnectAndSerializesEquivalentIDs(t *testing.T) {
	ctx, disconnect := context.WithCancel(context.Background())
	defer disconnect()
	product := reef.Product{ID: 44, Code: "OPP-1"}
	productWrites := 0
	bomWrites := 0
	var erpMu sync.Mutex
	erp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		erpMu.Lock()
		defer erpMu.Unlock()
		switch r.URL.Path {
		case "/api/v1/serverinfo":
			writeTestJSON(w, reef.ServerInfo{APIVersion: 1, DatabaseID: "db-a"})
		case "/api/products":
			if r.Method == http.MethodPost {
				productWrites++
				writeTestJSON(w, product)
			} else if productWrites == 0 {
				writeTestJSON(w, []reef.Product{})
			} else {
				writeTestJSON(w, []reef.Product{product})
			}
		case "/api/parts":
			writeTestJSON(w, reef.Part{ID: 83})
		case "/api/bom":
			bomWrites++
			disconnect()
			writeTestJSON(w, reef.BOMItem{ID: 12})
		default:
			http.NotFound(w, r)
		}
	}))
	defer erp.Close()
	st, err := store.Open(filepath.Join(t.TempDir(), "radar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer closeTestStore(t, st)
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	opportunity := &store.Opportunity{Keyword: "咖啡机", Name: "便携咖啡机"}
	if err := st.CreateOpportunity(context.Background(), opportunity); err != nil {
		t.Fatal(err)
	}
	lines := []domain.CostLine{{PartName: "咖啡机整机", Qty: 1, UnitPrice: 120}}
	cost, _ := domain.EstimateCost(lines, nil, nil)
	if err := st.SaveCost(context.Background(), opportunity.ID, lines, cost); err != nil {
		t.Fatal(err)
	}
	s := New(config.Config{Source: "fixture", ReefBase: erp.URL}, st)
	s.sessions["erp"] = &session{token: "token", user: reef.User{Role: reef.RoleAdmin},
		reefDatabaseID: "db-a", expires: time.Now().Add(time.Hour)}
	handler := s.Handler()
	adopt := func(ctx context.Context, id string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/opportunities/"+id+"/adopt", nil)
		req.AddCookie(&http.Cookie{Name: cookieName, Value: "erp"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- adopt(ctx, "1") }()
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("first request did not reach ERP BOM write")
	}
	second := adopt(context.Background(), "01")
	original := <-first
	if original.Code != 200 || !strings.Contains(original.Body.String(), `"status":"ok"`) {
		t.Fatalf("first adoption %d %s", original.Code, original.Body.String())
	}
	if second.Code != 200 || !strings.Contains(second.Body.String(), `"status":"exists"`) {
		t.Fatalf("equivalent path %d %s", second.Code, second.Body.String())
	}
	erpMu.Lock()
	defer erpMu.Unlock()
	if productWrites != 1 || bomWrites != 1 {
		t.Fatalf("product writes %d, BOM writes %d", productWrites, bomWrites)
	}
	receipt, err := st.SuccessfulAdoption(context.Background(), opportunity.ID, "db-a")
	if err != nil || receipt == nil || receipt.ProductID != product.ID || receipt.BOMCreated != 1 {
		t.Fatalf("receipt after disconnect: %+v, %v", receipt, err)
	}
}

func TestAdoptRequiresCost(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "radar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer closeTestStore(t, st)
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := New(config.Config{Source: "fixture"}, st)
	o := &store.Opportunity{Keyword: "x", Name: "x"}
	if err := st.CreateOpportunity(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	sess := &session{token: "t", user: reef.User{Role: reef.RoleAdmin}, expires: time.Now().Add(time.Hour)}
	const sid = "adopt-session"
	s.sessions[sid] = sess

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/opportunities/"+fmt.Sprint(o.ID)+"/adopt", strings.NewReader(""))
	req.AddCookie(&http.Cookie{Name: cookieName, Value: sid})
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "成本") {
		t.Fatalf("无成本应 400 并提示成本：%d %s", rec.Code, rec.Body.String())
	}
}

func TestAdoptBlockedInReadOnlyMode(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "radar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer closeTestStore(t, st)
	_ = st.Migrate(context.Background())
	cfg := config.Config{Source: "fixture", ReadOnly: true}
	s := New(cfg, st)
	o := &store.Opportunity{Keyword: "x", Name: "x"}
	_ = st.CreateOpportunity(context.Background(), o)
	const sid = "readonly-session"
	s.sessions[sid] = &session{token: "t", user: reef.User{Role: reef.RoleAdmin}, expires: time.Now().Add(time.Hour)}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/opportunities/"+fmt.Sprint(o.ID)+"/adopt", strings.NewReader(""))
	req.AddCookie(&http.Cookie{Name: cookieName, Value: sid})
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "只读") {
		t.Fatalf("只读模式应 403：%d %s", rec.Code, rec.Body.String())
	}
}

func TestAdoptPreviewRejectsNonAdmin(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "radar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer closeTestStore(t, st)
	_ = st.Migrate(context.Background())
	s := New(config.Config{Source: "fixture"}, st)
	const sid = "viewer-session"
	s.sessions[sid] = &session{token: "t", user: reef.User{Role: "warehouse"}, expires: time.Now().Add(time.Hour)}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/opportunities/1/adopt/preview", strings.NewReader(""))
	req.AddCookie(&http.Cookie{Name: cookieName, Value: sid})
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "管理员") {
		t.Fatalf("非管理员预检应 403：%d %s", rec.Code, rec.Body.String())
	}
}

func TestAdoptionReceiptReturnsSuccessfulProduct(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "radar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer closeTestStore(t, st)
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	o := &store.Opportunity{Keyword: "咖啡机", Name: "便携咖啡机"}
	if err := st.CreateOpportunity(ctx, o); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveAdoption(ctx, &store.Adoption{
		OpportunityID: o.ID, ProductID: 42, BOMCreated: 1, Status: "failed", Message: "旧失败",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveAdoption(ctx, &store.Adoption{
		OpportunityID: o.ID, ReefDatabaseID: "db-a", ProductID: 42, BOMCreated: 1, Status: "ok",
		Message: "已创建产品 OPP-1（#42）与 1 条 BOM", Operator: "admin",
	}); err != nil {
		t.Fatal(err)
	}

	erp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeTestJSON(w, reef.ServerInfo{APIVersion: 1, DatabaseID: "db-a"})
	}))
	defer erp.Close()
	s := New(config.Config{Source: "fixture", ReefBase: erp.URL}, st)
	const sid = "adoption-receipt-session"
	s.sessions[sid] = &session{token: "t", user: reef.User{Role: reef.RoleAdmin}, expires: time.Now().Add(time.Hour), reefDatabaseID: "db-a"}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/opportunities/"+fmt.Sprint(o.ID)+"/adoption", nil)
	req.AddCookie(&http.Cookie{Name: cookieName, Value: sid})
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("读取回执应 200：%d %s", rec.Code, rec.Body.String())
	}
	for _, want := range []string{`"product_id":42`, `"code":"OPP-1"`, `"bom_created":1`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("回执缺少 %s：%s", want, rec.Body.String())
		}
	}
}
