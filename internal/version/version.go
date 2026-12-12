// Package version parses tool versions and the many dialects of version
// constraints found in project manifests (npm ranges, PEP 440, Ruby
// pessimistic operators, Go/Rust minimums, plain pins from version files).
package version

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Version is a lenient semantic version. Parts records how many numeric
// components were present in the source text (1 for "18", 3 for "18.2.1").
type Version struct {
	Major, Minor, Patch int
	Parts               int
	Pre                 string
}

var versionRe = regexp.MustCompile(`(\d+)(?:\.(\d+))?(?:\.(\d+))?(?:[-+]?([0-9A-Za-z][0-9A-Za-z.-]*))?`)

// Parse extracts the first version-looking token from s. It accepts noise
// such as "v18.2.0", "go1.22.3", "jq-1.7.1" or "Python 3.12.1".
func Parse(s string) (Version, bool) {
	m := versionRe.FindStringSubmatch(s)
	if m == nil {
		return Version{}, false
	}
	v := Version{Parts: 1}
	v.Major, _ = strconv.Atoi(m[1])
	if m[2] != "" {
		v.Minor, _ = strconv.Atoi(m[2])
		v.Parts = 2
	}
	if m[3] != "" {
		v.Patch, _ = strconv.Atoi(m[3])
		v.Parts = 3
	}
	if v.Parts == 3 {
		v.Pre = m[4]
	}
	return v, true
}

// MustParse is Parse for tests and tables; it panics on bad input.
func MustParse(s string) Version {
	v, ok := Parse(s)
	if !ok {
		panic("version: cannot parse " + s)
	}
	return v
}

func (v Version) String() string {
	switch v.Parts {
	case 1:
		return strconv.Itoa(v.Major)
	case 2:
		return fmt.Sprintf("%d.%d", v.Major, v.Minor)
	}
	s := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.Pre != "" {
		s += "-" + v.Pre
	}
	return s
}

// Short renders major.minor, the granularity most tools care about.
func (v Version) Short() string {
	if v.Parts <= 1 {
		return strconv.Itoa(v.Major)
	}
	return fmt.Sprintf("%d.%d", v.Major, v.Minor)
}

// Compare orders versions by numeric components; missing parts count as 0.
// Pre-release tags are ignored: for environment checks "3.13.0rc1" is 3.13.
func Compare(a, b Version) int {
	switch {
	case a.Major != b.Major:
		return sign(a.Major - b.Major)
	case a.Minor != b.Minor:
		return sign(a.Minor - b.Minor)
	default:
		return sign(a.Patch - b.Patch)
	}
}

// SamePrefix reports whether a and b agree on their first n components.
func SamePrefix(a, b Version, n int) bool {
	if n >= 1 && a.Major != b.Major {
		return false
	}
	if n >= 2 && a.Minor != b.Minor {
		return false
	}
	if n >= 3 && a.Patch != b.Patch {
		return false
	}
	return true
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}

// next returns the smallest version that is strictly above every version
// matching the partial v ("18" -> 19.0.0, "18.2" -> 18.3.0).
func next(v Version) Version {
	switch v.Parts {
	case 1:
		return Version{Major: v.Major + 1, Parts: 3}
	case 2:
		return Version{Major: v.Major, Minor: v.Minor + 1, Parts: 3}
	}
	return Version{Major: v.Major, Minor: v.Minor, Patch: v.Patch + 1, Parts: 3}
}

func full(v Version) Version {
	v.Parts = 3
	return v
}

type comparator struct {
	op string // ">=", "<", "=", "!=" (all others are rewritten into these)
	v  Version
	// for "!=" on partial versions we exclude [v, hi)
	hi *Version
}

func (c comparator) match(v Version) bool {
	switch c.op {
	case ">=":
		return Compare(v, c.v) >= 0
	case ">":
		return Compare(v, c.v) > 0
	case "<":
		return Compare(v, c.v) < 0
	case "<=":
		return Compare(v, c.v) <= 0
	case "=":
		return Compare(v, c.v) == 0
	case "!=":
		if c.hi != nil {
			return Compare(v, c.v) < 0 || Compare(v, *c.hi) >= 0
		}
		return Compare(v, c.v) != 0
	}
	return false
}

// Constraint is a parsed version requirement. Groups are OR-ed; the
// comparators inside a group are AND-ed.
type Constraint struct {
	Raw     string
	groups  [][]comparator
	Any     bool // "*", "latest", "" ...
	Unknown bool // syntactically valid for its ecosystem, but not checkable ("stable", "lts/*", "system")
	// Exact is set when the constraint pins one specific version, e.g. the
	// contents of .nvmrc or .python-version. Drift detection uses it.
	Exact *Version
}

// ltsNames maps Node.js LTS codenames to their major versions.
var ltsNames = map[string]int{
	"argon": 4, "boron": 6, "carbon": 8, "dubnium": 10, "erbium": 12,
	"fermium": 14, "gallium": 16, "hydrogen": 18, "iron": 20, "jod": 22, "krypton": 24,
}

var anyWords = map[string]bool{"": true, "*": true, "x": true, "X": true, "latest": true, "any": true, "current": true, "node": true}
var unknownWords = map[string]bool{"stable": true, "beta": true, "nightly": true, "system": true, "lts": true, "lts/*": true, "lts/-1": true, "ref:": true}

// ParseConstraint understands npm ranges (^, ~, x-ranges, hyphen ranges, ||),
// PEP 440 (~=, ==3.11.*, comma lists), Ruby (~>), and bare pins. A bare
// partial version such as "18" means "any 18.x".
func ParseConstraint(s string) (Constraint, error) {
	raw := strings.TrimSpace(s)
	c := Constraint{Raw: raw}
	low := strings.ToLower(raw)
	low = strings.Trim(low, `"'`)
	if anyWords[low] {
		c.Any = true
		return c, nil
	}
	if strings.HasPrefix(low, "lts/") {
		if major, ok := ltsNames[strings.TrimPrefix(low, "lts/")]; ok {
			return ParseConstraint(strconv.Itoa(major))
		}
		c.Unknown = true
		return c, nil
	}
	if unknownWords[low] || strings.HasPrefix(low, "nightly") || strings.HasPrefix(low, "beta") || strings.HasPrefix(low, "stable") {
		c.Unknown = true
		return c, nil
	}
	for _, alt := range strings.Split(low, "||") {
		g, err := parseGroup(strings.TrimSpace(alt))
		if err != nil {
			return Constraint{Raw: raw}, err
		}
		if g == nil { // "*" inside an alternative
			c.Any = true
			c.groups = nil
			return c, nil
		}
		c.groups = append(c.groups, g)
	}
	if len(c.groups) == 1 && len(c.groups[0]) == 1 && c.groups[0][0].op == "=" {
		v := c.groups[0][0].v
		c.Exact = &v
	} else if bare := strings.TrimLeft(low, "=v"); bareRe.MatchString(bare) {
		// a bare partial like "3.11" behaves like a pin at that granularity
		if p, ok := parsePartial(bare); ok {
			c.Exact = &p
		}
	}
	return c, nil
}

// MustConstraint is ParseConstraint for tables and tests.
func MustConstraint(s string) Constraint {
	c, err := ParseConstraint(s)
	if err != nil {
		panic(err)
	}
	return c
}

var bareRe = regexp.MustCompile(`^\d+(\.\d+){0,2}(\.[x*])?$`)

var opSpaceRe = regexp.MustCompile(`(~>|~=|===|==|>=|<=|!=|\^|~|>|<|=)\s+`)

var tokenRe = regexp.MustCompile(`^(~>|~=|===|==|>=|<=|!=|\^|~|>|<|=)?\s*v?([0-9xX*][0-9A-Za-z.*+-]*)$`)

func parseGroup(s string) ([]comparator, error) {
	if anyWords[s] {
		return nil, nil
	}
	// hyphen range: "1.2 - 2.3"
	if parts := strings.SplitN(s, " - ", 2); len(parts) == 2 {
		lo, ok1 := parsePartial(strings.TrimSpace(parts[0]))
		hi, ok2 := parsePartial(strings.TrimSpace(parts[1]))
		if !ok1 || !ok2 {
			return nil, fmt.Errorf("bad hyphen range %q", s)
		}
		cs := []comparator{{op: ">=", v: full(lo)}}
		if hi.Parts == 3 {
			cs = append(cs, comparator{op: "<=", v: hi})
		} else {
			cs = append(cs, comparator{op: "<", v: next(hi)})
		}
		return cs, nil
	}
	// glue operators to their operand ("> = 18", ">= 18" -> ">=18")
	s = opSpaceRe.ReplaceAllString(s, "$1")
	fields := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
	var out []comparator
	for _, f := range fields {
		m := tokenRe.FindStringSubmatch(f)
		if m == nil {
			return nil, fmt.Errorf("unrecognised constraint token %q", f)
		}
		op, operand := m[1], m[2]
		if anyWords[operand] {
			continue
		}
		v, ok := parsePartial(operand)
		if !ok {
			return nil, fmt.Errorf("bad version %q", operand)
		}
		out = append(out, expand(op, v)...)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// parsePartial parses "18", "18.x", "3.11.*", "1.2.3-rc.1".
func parsePartial(s string) (Version, bool) {
	s = strings.TrimPrefix(s, "v")
	segs := strings.Split(s, ".")
	var kept []string
	for _, seg := range segs {
		if seg == "x" || seg == "X" || seg == "*" {
			break
		}
		kept = append(kept, seg)
	}
	if len(kept) == 0 {
		return Version{}, false
	}
	v, ok := Parse(strings.Join(kept, "."))
	if !ok {
		return v, false
	}
	if len(kept) < v.Parts {
		v.Parts = len(kept)
	}
	return v, true
}

func expand(op string, v Version) []comparator {
	switch op {
	case "", "=", "==", "===":
		if v.Parts == 3 {
			return []comparator{{op: "=", v: v}}
		}
		return []comparator{{op: ">=", v: full(v)}, {op: "<", v: next(v)}}
	case "!=":
		if v.Parts == 3 {
			return []comparator{{op: "!=", v: v}}
		}
		hi := next(v)
		return []comparator{{op: "!=", v: full(v), hi: &hi}}
	case ">=":
		return []comparator{{op: ">=", v: full(v)}}
	case ">":
		if v.Parts == 3 {
			return []comparator{{op: ">", v: v}}
		}
		return []comparator{{op: ">=", v: next(v)}}
	case "<":
		return []comparator{{op: "<", v: full(v)}}
	case "<=":
		if v.Parts == 3 {
			return []comparator{{op: "<=", v: v}}
		}
		return []comparator{{op: "<", v: next(v)}}
	case "^":
		hi := Version{Major: v.Major + 1, Parts: 3}
		if v.Major == 0 && v.Parts >= 2 {
			if v.Minor > 0 || v.Parts == 2 {
				hi = Version{Major: 0, Minor: v.Minor + 1, Parts: 3}
			} else {
				hi = Version{Major: 0, Minor: 0, Patch: v.Patch + 1, Parts: 3}
			}
		}
		return []comparator{{op: ">=", v: full(v)}, {op: "<", v: hi}}
	case "~":
		if v.Parts == 1 {
			return []comparator{{op: ">=", v: full(v)}, {op: "<", v: next(v)}}
		}
		return []comparator{{op: ">=", v: full(v)}, {op: "<", v: Version{Major: v.Major, Minor: v.Minor + 1, Parts: 3}}}
	case "~>", "~=":
		switch v.Parts {
		case 1:
			return []comparator{{op: ">=", v: full(v)}}
		case 2:
			return []comparator{{op: ">=", v: full(v)}, {op: "<", v: Version{Major: v.Major + 1, Parts: 3}}}
		}
		return []comparator{{op: ">=", v: v}, {op: "<", v: Version{Major: v.Major, Minor: v.Minor + 1, Parts: 3}}}
	}
	return nil
}

// Check reports whether v satisfies the constraint. Unknown constraints
// always match (we cannot prove a mismatch).
func (c Constraint) Check(v Version) bool {
	if c.Any || c.Unknown || len(c.groups) == 0 {
		return true
	}
	for _, g := range c.groups {
		ok := true
		for _, cmp := range g {
			if !cmp.match(v) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// Min returns the lowest version that the constraint explicitly allows,
// i.e. the smallest lower bound across alternatives. ok is false when the
// constraint has no lower bound.
func (c Constraint) Min() (Version, bool) {
	var best Version
	found := false
	for _, g := range c.groups {
		for _, cmp := range g {
			if cmp.op == ">=" || cmp.op == "=" || cmp.op == ">" {
				if !found || Compare(cmp.v, best) < 0 {
					best, found = cmp.v, true
				}
			}
		}
	}
	if c.Exact != nil {
		return *c.Exact, true
	}
	return best, found
}

// IsAny reports whether the constraint accepts every version.
func (c Constraint) IsAny() bool { return c.Any || (!c.Unknown && len(c.groups) == 0) }

// Overlaps reports whether there is plausibly a version satisfying both
// constraints. It probes the lower bounds of each side, which is exact for
// the shapes found in real projects (ranges and pins).
func Overlaps(a, b Constraint) bool {
	if a.IsAny() || b.IsAny() || a.Unknown || b.Unknown {
		return true
	}
	var probes []Version
	for _, c := range []Constraint{a, b} {
		for _, g := range c.groups {
			for _, cmp := range g {
				probes = append(probes, full(cmp.v))
				if cmp.op == "<" && (cmp.v.Patch > 0 || cmp.v.Minor > 0 || cmp.v.Major > 0) {
					// probe just below an exclusive upper bound
					pv := cmp.v
					switch {
					case pv.Patch > 0:
						pv.Patch--
					case pv.Minor > 0:
						pv.Minor--
						pv.Patch = 999
					default:
						pv.Major--
						pv.Minor, pv.Patch = 999, 999
					}
					probes = append(probes, pv)
				}
			}
		}
	}
	for _, p := range probes {
		if a.Check(p) && b.Check(p) {
			return true
		}
	}
	return false
}
