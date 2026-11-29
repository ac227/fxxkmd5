package main

import "testing"

func TestParseMD5AndCharset(t *testing.T) {
	if _, _, err := parseMD5("e10adc3949ba59abbe56e057f20f883e"); err != nil {
		t.Fatalf("parseMD5: %v", err)
	}
	if _, _, err := parseMD5("not-a-hash"); err == nil {
		t.Fatal("expected invalid md5 error")
	}
	chars, err := parseCharset("digit")
	if err != nil || len(chars) != 10 {
		t.Fatalf("digit charset: %v len=%d", err, len(chars))
	}
	cs, err := parseCharset("lower,digit")
	if err != nil || len(cs) < 30 {
		t.Fatalf("combined charset: %v", err)
	}
}

func TestPlanTotalDigit6(t *testing.T) {
	chars, err := parseCharset("digit")
	if err != nil {
		t.Fatal(err)
	}
	_, total, err := buildPlan(6, 6, len(chars))
	if err != nil || total != 1_000_000 {
		t.Fatalf("plan 6-6 digit: total=%d err=%v", total, err)
	}
}