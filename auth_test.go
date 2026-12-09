package main

import (
	"strings"
	"testing"
	"time"
)

func TestHashVerifyPassword(t *testing.T) {
	hash, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(hash, "pbkdf2-sha256$210000$") {
		t.Fatalf("unexpected hash format: %q", hash)
	}
	if !VerifyPassword(hash, "correct horse battery") {
		t.Fatal("correct password rejected")
	}
	if VerifyPassword(hash, "wrong") {
		t.Fatal("wrong password accepted")
	}
	if VerifyPassword("garbage", "correct horse battery") {
		t.Fatal("malformed hash accepted")
	}
	if VerifyPassword("pbkdf2-sha256$10$c2FsdA$a2V5", "x") {
		t.Fatal("hash with too few iterations accepted")
	}
}

func TestSessionStoreExpiryAndClear(t *testing.T) {
	s := newSessionStore(time.Hour)
	a := s.Create()
	b := s.Create()
	if s.Get(a.Token) == nil || s.Get(b.Token) == nil {
		t.Fatal("fresh sessions not found")
	}
	s.ClearExcept(a.Token)
	if s.Get(b.Token) != nil {
		t.Fatal("ClearExcept kept another session")
	}
	if s.Get(a.Token) == nil {
		t.Fatal("ClearExcept removed the current session")
	}
	if a.CSRF == a.Token {
		t.Fatal("CSRF token must differ from session token")
	}

	expired := newSessionStore(-time.Second)
	e := expired.Create()
	if expired.Get(e.Token) != nil {
		t.Fatal("expired session returned")
	}
}

func TestSessionCreateSweepsExpired(t *testing.T) {
	s := newSessionStore(-time.Second)
	old := s.Create()
	s.ttl = time.Hour
	s.Create()
	if _, ok := s.m[old.Token]; ok {
		t.Fatal("expired session was not swept on create")
	}
}

func TestLoginLimiter(t *testing.T) {
	l := newLoginLimiter()
	for i := 0; i < 6; i++ {
		if l.Blocked("10.0.0.1") {
			t.Fatalf("blocked after %d failures", i)
		}
		l.Fail("10.0.0.1")
	}
	if !l.Blocked("10.0.0.1") {
		t.Fatal("not blocked after 6 failures")
	}
	if l.Blocked("10.0.0.2") {
		t.Fatal("one IP's failures blocked another IP")
	}
	l.Success("10.0.0.1")
	if l.Blocked("10.0.0.1") {
		t.Fatal("success did not reset the counter")
	}
}
