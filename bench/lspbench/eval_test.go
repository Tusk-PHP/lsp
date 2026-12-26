package main

import (
	"encoding/json"
	"testing"
)

func TestGradeHover(t *testing.T) {
	for _, c := range []struct {
		name   string
		expect Expect
		text   string
		want   string
	}{
		{"every text", Expect{Contains: []string{"Foo", "Bar"}}, "Foo Bar", StatusPass},
		{"one missing", Expect{Contains: []string{"Foo", "Bar"}}, "Foo", StatusFail},
		{"a forbidden one", Expect{Contains: []string{"Foo"}, NotContains: []string{"mixed"}}, "Foo mixed", StatusFail},
		{"the first of several", Expect{ContainsAny: []string{"string", "'P1D'|'P1M'"}}, "string $interval", StatusPass},
		{"another of several", Expect{ContainsAny: []string{"string", "'P1D'|'P1M'"}}, "'P1D'|'P1M' $interval", StatusPass},
		{"none of several", Expect{ContainsAny: []string{"string", "'P1D'|'P1M'"}}, "mixed $interval", StatusFail},
		{"one of several, and one missing", Expect{Contains: []string{"Foo"}, ContainsAny: []string{"string"}}, "string", StatusFail},
		{"nothing", Expect{ContainsAny: []string{"string"}}, "", StatusFail},
	} {
		raw, err := json.Marshal(map[string]any{"contents": c.text})
		if err != nil {
			t.Fatal(err)
		}
		res := CaseResult{Meta: map[string]any{}}
		(&session{}).grade(Case{Feature: "hover", Expect: c.expect}, raw, &res, "", Position{})
		if res.Status != c.want {
			t.Errorf("%s: %v (%s), want %v", c.name, res.Status, res.Detail, c.want)
		}
	}
}
