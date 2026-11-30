package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rf-us/zhihai-radar/internal/config"
	"github.com/rf-us/zhihai-radar/internal/reef"
	"github.com/rf-us/zhihai-radar/internal/store"
)

// newAnalyzeTestServer 用真实快照目录起服务：只内置便携咖啡机一份，
// 用来区分"查得到"与"查不到"两条路径。
func newAnalyzeTestServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()

	fixtureDir := t.TempDir()
	// 至少两份：Fixture 只有一份时会退化成"任何关键词都用这份"，
	// 那样测不出"查不到"的路径。
	for _, name := range []string{"便携咖啡机.json", "折叠露营灯.json"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "fixtures", name))
		if err != nil {
			t.Fatalf("读取快照 %s 失败：%v", name, err)
		}
		if err := os.WriteFile(filepath.Join(fixtureDir, name), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	st, err := store.Open(filepath.Join(t.TempDir(), "radar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeTestStore(t, st) })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}

	s := New(config.Config{
		Source:         "fixture",
		FixtureDirPath: fixtureDir,
		DataDir:        t.TempDir(),
	}, st)
	const sid = "analyze-session"
	s.sessions[sid] = &session{token: "t", user: reef.User{Role: reef.RoleAdmin}, expires: time.Now().Add(time.Hour)}
	return httptest.NewServer(s.Handler()), st
}

func postAnalyze(t *testing.T, ts *httptest.Server, keyword string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/analyze",
		strings.NewReader(`{"keyword":"`+keyword+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: cookieName, Value: "analyze-session"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestAnalyzeRejectsWhenSearchesHaveNoData(t *testing.T) {
	ts, st := newAnalyzeTestServer(t)
	defer ts.Close()

	resp := postAnalyze(t, ts, "筋膜枪")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("查不到数据时应返回 422，得到 %d", resp.StatusCode)
	}
	// 关键：不能留下一条 0 分机会
	list, err := st.ListOpportunities(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("不应落库，得到 %d 条", len(list))
	}
}

func TestAnalyzeSavesWhenFixtureHits(t *testing.T) {
	ts, st := newAnalyzeTestServer(t)
	defer ts.Close()

	resp := postAnalyze(t, ts, "便携咖啡机")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("内置品类应成功，得到 %d", resp.StatusCode)
	}
	list, err := st.ListOpportunities(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("应落库 1 条，得到 %d", len(list))
	}
}
