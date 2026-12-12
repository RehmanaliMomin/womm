package version

import "testing"

func TestParse(t *testing.T) {
	cases := map[string]string{
		"v18.17.0":                         "18.17.0",
		"go version go1.22.3 darwin/arm64": "1.22.3",
		"jq-1.7.1":                         "1.7.1",
		"Python 3.12.1":                    "3.12.1",
		"ruby 3.2.2p53 (2023-03-30)":       "3.2.2-p53",
		"libprotoc 25.1":                   "25.1",
		"18":                               "18",
	}
	for in, want := range cases {
		v, ok := Parse(in)
		if !ok || v.String() != want {
			t.Errorf("Parse(%q) = %v, %v; want %s", in, v, ok, want)
		}
	}
	if _, ok := Parse("no digits here"); ok {
		t.Error("expected failure")
	}
}

func TestConstraintCheck(t *testing.T) {
	cases := []struct {
		c    string
		v    string
		want bool
	}{
		{">=18", "22.4.0", true},
		{">=18", "16.20.0", false},
		{">=18 <21", "20.1.0", true},
		{">=18 <21", "21.0.0", false},
		{"^18.2.0", "18.9.1", true},
		{"^18.2.0", "19.0.0", false},
		{"^0.2.3", "0.2.9", true},
		{"^0.2.3", "0.3.0", false},
		{"~18.2", "18.2.7", true},
		{"~18.2", "18.3.0", false},
		{"18.x", "18.1.0", true},
		{"18.x", "20.0.0", false},
		{"18", "18.19.0", true},
		{"18", "20.0.0", false},
		{"18.17.0", "18.17.0", true},
		{"18.17.0", "18.19.0", false},
		{"v20.10.0", "20.10.0", true},
		{"16 || 18 || 20", "18.3.0", true},
		{"16 || 18 || 20", "19.3.0", false},
		{"18 - 20", "20.9.0", true},
		{"18 - 20", "21.0.0", false},
		{">=3.9,<3.13", "3.12.4", true},
		{">=3.9,<3.13", "3.13.0", false},
		{"~=3.10", "3.12.0", true},
		{"~=3.10", "4.0.0", false},
		{"==3.11.*", "3.11.9", true},
		{"==3.11.*", "3.12.0", false},
		{"~> 3.2", "3.3.0", true},
		{"~> 3.2.1", "3.3.0", false},
		{"~> 3.2.1", "3.2.5", true},
		{">= 18.0.0", "18.0.0", true},
		{">18", "18.5.0", false},
		{">18", "19.0.0", true},
		{"<=18", "18.9.0", true},
		{"!=3.12.*", "3.12.1", false},
		{"!=3.12.*", "3.11.1", true},
		{"lts/hydrogen", "18.1.0", true},
		{"lts/hydrogen", "20.1.0", false},
		{"*", "1.0.0", true},
		{"stable", "1.0.0", true},
	}
	for _, tc := range cases {
		c, err := ParseConstraint(tc.c)
		if err != nil {
			t.Fatalf("ParseConstraint(%q): %v", tc.c, err)
		}
		if got := c.Check(MustParse(tc.v)); got != tc.want {
			t.Errorf("%q.Check(%s) = %v, want %v", tc.c, tc.v, got, tc.want)
		}
	}
}

func TestConstraintExactAndMin(t *testing.T) {
	c := MustConstraint("18.17.0")
	if c.Exact == nil || c.Exact.String() != "18.17.0" {
		t.Fatalf("exact = %v", c.Exact)
	}
	c = MustConstraint("3.11")
	if c.Exact == nil || c.Exact.Short() != "3.11" {
		t.Fatalf("partial pin exact = %v", c.Exact)
	}
	if MustConstraint(">=18").Exact != nil {
		t.Fatal("range must not be exact")
	}
	m, ok := MustConstraint(">=3.9,<3.13").Min()
	if !ok || m.Short() != "3.9" {
		t.Fatalf("min = %v %v", m, ok)
	}
	if !MustConstraint("stable").Unknown {
		t.Fatal("stable should be unknown")
	}
	if _, err := ParseConstraint("%%garbage%%"); err == nil {
		t.Fatal("expected error")
	}
}

func TestOverlaps(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{">=18", "20", true},
		{"18", "20", false},
		{">=3.9", "3.8", false},
		{">=1.21", "1.22.3", true},
		{"^18.2.0", "18", true},
		{"<18", ">=18", false},
	}
	for _, tc := range cases {
		if got := Overlaps(MustConstraint(tc.a), MustConstraint(tc.b)); got != tc.want {
			t.Errorf("Overlaps(%q,%q) = %v want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSamePrefix(t *testing.T) {
	if !SamePrefix(MustParse("3.11.2"), MustParse("3.11.9"), 2) {
		t.Fatal("3.11.x should match on 2 parts")
	}
	if SamePrefix(MustParse("3.11.2"), MustParse("3.12.0"), 2) {
		t.Fatal("3.11 vs 3.12")
	}
}
