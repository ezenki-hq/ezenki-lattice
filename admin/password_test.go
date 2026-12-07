package admin

import "testing"

func TestPasswordEncoding(t *testing.T) {
	first, err := hashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	second, err := hashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("password hashes reused a salt")
	}
	if !verifyPassword(first, "correct horse battery staple") {
		t.Fatal("valid password rejected")
	}
	if verifyPassword(first, "wrong password") {
		t.Fatal("invalid password accepted")
	}
	if verifyPassword("bad", "correct horse battery staple") {
		t.Fatal("malformed hash accepted")
	}
}
