package erpticket

import (
	"strings"
	"testing"
	"time"
)

func TestRoundTrip(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	token := Sign([]byte("secret"), "sid-1", now, 5*time.Minute)
	sid, err := Verify([]byte("secret"), token, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if sid != "sid-1" {
		t.Fatalf("sid=%q", sid)
	}
}

func TestTampered(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	token := Sign([]byte("secret"), "sid-1", now, time.Minute)
	parts := strings.Split(token, ".")
	parts[1] = "AAAA"
	if _, err := Verify([]byte("secret"), strings.Join(parts, "."), now); err != ErrSignature {
		t.Fatalf("want ErrSignature, got %v", err)
	}
}

func TestExpired(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	token := Sign([]byte("secret"), "sid-1", now, time.Minute)
	if _, err := Verify([]byte("secret"), token, now.Add(2*time.Minute)); err != ErrExpired {
		t.Fatalf("want ErrExpired, got %v", err)
	}
}

func TestWrongSecret(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	token := Sign([]byte("secret"), "sid-1", now, time.Minute)
	if _, err := Verify([]byte("other"), token, now); err != ErrSignature {
		t.Fatalf("want ErrSignature, got %v", err)
	}
}

func TestMalformed(t *testing.T) {
	if _, err := Verify([]byte("secret"), "not-a-ticket", time.Now()); err != ErrMalformed {
		t.Fatalf("want ErrMalformed, got %v", err)
	}
}
