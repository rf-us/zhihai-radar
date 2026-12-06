package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rf-us/zhihai-radar/internal/erpticket"
)

func TestERPUIURLSignsPublicTicket(t *testing.T) {
	secret := []byte("ticket-secret")
	s := &Server{erpPublicBase: "https://erp.example.com/", erpTicketSecret: secret}
	raw := s.erpUIURL("sid-1", true)
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Host != "erp.example.com" {
		t.Fatalf("host=%q", u.Host)
	}
	token := u.Query().Get("t")
	sid, err := erpticket.Verify(secret, token, time.Now())
	if err != nil {
		t.Fatalf("票据应可校验：%v", err)
	}
	if sid != "sid-1" {
		t.Fatalf("sid=%q", sid)
	}
}

func TestOpenERPUReturnsClientOpenForPublicBase(t *testing.T) {
	s := &Server{erpPublicBase: "https://erp.example.com/", erpTicketSecret: []byte("secret")}
	req := httptest.NewRequest(http.MethodPost, "/api/reef/open-ui", nil)
	req.AddCookie(&http.Cookie{Name: cookieName, Value: "sid-1"})
	rec := httptest.NewRecorder()
	s.handleOpenERPUI(rec, req, &session{oauth: true})
	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"clientOpen":true`) {
		t.Fatalf("公网 ERP 应交给客户端打开：%s", rec.Body.String())
	}
}

func TestERPUIURLFallsBackToLocalProxy(t *testing.T) {
	s := &Server{reefStatus: func() map[string]any {
		return map[string]any{"uiBase": "http://127.0.0.1:8085/"}
	}}
	if got := s.erpUIURL("sid", false); got != "http://127.0.0.1:8085/" {
		t.Fatalf("local uiBase=%q", got)
	}
	if got := s.erpUIURL("sid", true); got != "http://127.0.0.1:8085/?demo=1" {
		t.Fatalf("OAuth 会话应带 demo 标记：%q", got)
	}
}
