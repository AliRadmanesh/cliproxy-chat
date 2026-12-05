package auth

import "testing"

func TestSignVerify(t *testing.T) {
	s := NewSigner([]byte("0123456789abcdef0123456789abcdef"))
	v := s.Sign(Session{UserID: 7})
	got, err := s.Verify(v)
	if err != nil || got.UserID != 7 || got.Admin {
		t.Fatalf("%+v %v", got, err)
	}
	// tampered payload / other key / garbage must all fail
	if _, err := s.Verify("x" + v); err == nil {
		t.Error("tampered cookie accepted")
	}
	if _, err := NewSigner([]byte("another-secret-another-secret-12")).Verify(v); err == nil {
		t.Error("cookie verified under a different key")
	}
	if _, err := s.Verify("garbage"); err == nil {
		t.Error("garbage accepted")
	}
}
