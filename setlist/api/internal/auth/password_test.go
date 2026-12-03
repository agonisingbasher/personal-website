package auth

import "testing"

func TestPasswordHashAndValidation(t *testing.T) {
	if err := ValidatePassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
	encoded, err := HashPassword("uma-senha-longa-para-teste")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword(encoded, "uma-senha-longa-para-teste") {
		t.Fatal("valid password did not verify")
	}
	if VerifyPassword(encoded, "senha-errada") {
		t.Fatal("incorrect password verified")
	}
	if VerifyPassword("$argon2id$v=19$m=4294967295,t=3,p=1$bad$bad", "x") {
		t.Fatal("untrusted hash parameters were accepted")
	}
}
