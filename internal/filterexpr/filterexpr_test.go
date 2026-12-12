package filterexpr

import (
	"reflect"
	"strings"
	"testing"

	"github.com/dewab-org/dfx/internal/mountinfo"
)

// fixture is a local APFS volume, 90% used by the Used/(Used+Free) rule, with
// inode data. Every field has a distinctive value so a predicate wired to the
// wrong field cannot pass by coincidence.
func fixture() mountinfo.Mount {
	return mountinfo.Mount{
		Source: "/dev/disk3s5", MountPoint: "/Users/Data", FSType: "apfs",
		Total: 2_000_000_000_000, Used: 900_000_000_000, Free: 100_000_000_000,
		InodesTotal: 1000, InodesUsed: 250, InodesFree: 750,
		Local: true, ReadOnly: true, Root: true, Hidden: true,
		Snapshot: true, Pseudo: true, Bind: true,
		Container: "disk3",
	}
}

// noInodes is a mount that reports no inode figures at all, as APFS and
// network filesystems often do.
func noInodes() mountinfo.Mount {
	m := fixture()
	m.InodesTotal, m.InodesUsed, m.InodesFree = 0, 0, 0
	return m
}

func mustParse(t *testing.T, s string) *Expr {
	t.Helper()
	e, err := Parse(s)
	if err != nil {
		t.Fatalf("Parse(%q): %v", s, err)
	}
	return e
}

func TestMatchEveryField(t *testing.T) {
	m := fixture()
	tests := []struct {
		expr string
		want bool
	}{
		{"size = 2T", true},
		{"size > 1T", true},
		{"used >= 900G", true},
		{"used < 900G", false},
		{"avail <= 100G", true},
		{"avail != 100G", false},
		{"inodes = 1000", true},
		{"iused > 249", true},
		{"ifree < 751", true},
		{"use = 90%", true},
		{"iuse = 25%", true},
		{"iuse < 0.5", true},
		{"source ~ disk3s5", true},
		{"type = apfs", true},
		{"mount = /Users/Data", true},
		{"container = disk3", true},
		{"local", true},
		// remote is Remote(), which is false for a pseudo mount even though
		// Local is true here; see TestRemoteIsNotNotLocal for the other side.
		{"remote", false},
		{"snapshot", true},
		{"hidden", true},
		{"pseudo", true},
		{"bind", true},
		{"readonly", true},
		{"root", true},
	}
	for _, tt := range tests {
		if got := mustParse(t, tt.expr).Match(m); got != tt.want {
			t.Errorf("Match(%q) = %v, want %v", tt.expr, got, tt.want)
		}
	}
}

func TestBoolFieldsFalse(t *testing.T) {
	// A zero Mount has every flag clear; each bare name must read its own
	// flag, not someone else's. remote is excluded: Remote() is true for a
	// zero Mount (not local, not pseudo), which TestRemoteIsNotNotLocal covers.
	for _, f := range []string{"local", "snapshot", "hidden", "pseudo", "bind", "readonly", "root"} {
		if mustParse(t, f).Match(mountinfo.Mount{}) {
			t.Errorf("%q matched a zero Mount", f)
		}
		if !mustParse(t, "!"+f).Match(mountinfo.Mount{}) {
			t.Errorf("!%s did not match a zero Mount", f)
		}
	}
}

func TestRemoteIsNotNotLocal(t *testing.T) {
	tests := []struct {
		name         string
		m            mountinfo.Mount
		remote, loc  bool
		notLocalWant bool
	}{
		{"smb share", mountinfo.Mount{}, true, false, true},
		{"local disk", mountinfo.Mount{Local: true}, false, true, false},
		// autofs: MNT_LOCAL clear, but pseudo. !local would be true; remote
		// must not be. This is the bug Remote() exists to avoid.
		{"autofs", mountinfo.Mount{Pseudo: true}, false, false, true},
	}
	for _, tt := range tests {
		if got := mustParse(t, "remote").Match(tt.m); got != tt.remote {
			t.Errorf("%s: remote = %v, want %v", tt.name, got, tt.remote)
		}
		if got := mustParse(t, "local").Match(tt.m); got != tt.loc {
			t.Errorf("%s: local = %v, want %v", tt.name, got, tt.loc)
		}
		if got := mustParse(t, "!local").Match(tt.m); got != tt.notLocalWant {
			t.Errorf("%s: !local = %v, want %v", tt.name, got, tt.notLocalWant)
		}
	}
}

func TestOperators(t *testing.T) {
	m := fixture() // inodes = 1000
	tests := []struct {
		expr string
		want bool
	}{
		{"inodes = 1000", true},
		{"inodes == 1000", true},
		{"inodes != 1000", false},
		{"inodes <> 1000", false},
		{"inodes <> 999", true},
		{"inodes < 1000", false},
		{"inodes <= 1000", true},
		{"inodes > 1000", false},
		{"inodes >= 1000", true},
		{"type ~ AP", true},
		{"type != ext4", true},
		{"type <> apfs", false},
		{"type == apfs", true},
	}
	for _, tt := range tests {
		if got := mustParse(t, tt.expr).Match(m); got != tt.want {
			t.Errorf("Match(%q) = %v, want %v", tt.expr, got, tt.want)
		}
	}
}

func TestParseAndCanonicalForm(t *testing.T) {
	tests := []struct{ in, want string }{
		{"local", "local"},
		{"!local", "!local"},
		{"!!local", "!!local"},
		{"size > 1G", "size > 1G"},
		{"size==1G", "size = 1G"},
		{"type<>apfs", "type != apfs"},
		{"size<=1k", "size <= 1k"},
		{"size >= 1Ki", "size >= 1Ki"},
		{"type ~ ap", "type ~ ap"},
		{"local & remote", "local & remote"},
		// , is a synonym for &: it renders as the canonical form.
		{"local,remote", "local & remote"},
		{"local | remote", "local | remote"},
		// Precedence: & binds tighter than |, so no parentheses appear.
		{"local|remote&root", "local | remote & root"},
		{"(local|remote)&root", "(local | remote) & root"},
		{"local&(remote|root)", "local & (remote | root)"},
		// Redundant parentheses are dropped; they only matter when they
		// change the tree.
		{"(local)&(remote)", "local & remote"},
		{"local|(remote&root)", "local | remote & root"},
		{"!(local|remote)", "!(local | remote)"},
		{"!(local&remote)", "!(local & remote)"},
		{"!local&remote", "!local & remote"},
		// Same-kind nesting is associative and flattens.
		{"(local&remote)&root", "local & remote & root"},
		{"local|(remote|root)", "local | remote | root"},
		{"((local))", "local"},
		{"  local  ", "local"},
		{"use>90%,local", "use > 90% & local"},
		{`type = "my fs"`, `type = "my fs"`},
		{`type = 'a"b'`, `type = 'a"b'`},
		{`type = ""`, `type = ""`},
		{`type = "apfs"`, `type = apfs`},
	}
	for _, tt := range tests {
		e := mustParse(t, tt.in)
		if got := e.String(); got != tt.want {
			t.Errorf("Parse(%q).String() = %q, want %q", tt.in, got, tt.want)
		}
		// Canonical output must itself parse to the same canonical output.
		if again := mustParse(t, e.String()); !reflect.DeepEqual(again, e) {
			t.Errorf("round trip of %q is not stable: %q", tt.in, e.String())
		}
	}
}

func TestPrecedenceTreesAreIdentical(t *testing.T) {
	tests := []struct{ a, b string }{
		// The headline precedence claim: & before |.
		{"local|remote&root", "local|(remote&root)"},
		{"local&remote|root", "(local&remote)|root"},
		// ! before &.
		{"!local&remote", "(!local)&remote"},
		{"local,remote|root", "(local&remote)|root"},
		{"local&remote&root", "local,remote,root"},
	}
	for _, tt := range tests {
		a, b := mustParse(t, tt.a), mustParse(t, tt.b)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%q and %q parse to different trees (%q vs %q)", tt.a, tt.b, a, b)
		}
	}
	// And the other grouping must differ, or the test above proves nothing.
	if reflect.DeepEqual(mustParse(t, "local|remote&root"), mustParse(t, "(local|remote)&root")) {
		t.Error("parentheses did not change the tree")
	}
}

func TestParenthesesChangeMeaning(t *testing.T) {
	m := mountinfo.Mount{Local: true} // local only
	// Unparenthesised: local | (remote & root) is true via local.
	if !mustParse(t, "local|remote&root").Match(m) {
		t.Error("local|remote&root should match")
	}
	// Parenthesised: (local | remote) & root is false, root being clear.
	if mustParse(t, "(local|remote)&root").Match(m) {
		t.Error("(local|remote)&root should not match")
	}
	if mustParse(t, "!(local|remote)").Match(m) {
		t.Error("!(local|remote) should not match")
	}
}

func TestSizes(t *testing.T) {
	tests := []struct {
		expr string
		size uint64 // the Total at which "size = EXPR" must hold
	}{
		{"1024", 1024},
		{"0", 0},
		{"1k", 1000},
		{"1Ki", 1024},
		{"1M", 1_000_000},
		{"1Mi", 1 << 20},
		{"500M", 500_000_000},
		{"1G", 1_000_000_000},
		{"1Gi", 1 << 30},
		{"1T", 1_000_000_000_000},
		{"1Ti", 1 << 40},
		{"1P", 1_000_000_000_000_000},
		{"1Pi", 1 << 50},
		// Exact: a float64 pipeline could land on 1499999999999.
		{"1.5T", 1_500_000_000_000},
		{"1.5Ki", 1536},
		{".5k", 500},
		{"2.", 2},
	}
	for _, tt := range tests {
		e := mustParse(t, "size = "+tt.expr)
		if !e.Match(mountinfo.Mount{Total: tt.size}) {
			t.Errorf("size = %s did not match Total=%d", tt.expr, tt.size)
		}
		if e.Match(mountinfo.Mount{Total: tt.size + 1}) {
			t.Errorf("size = %s matched Total=%d", tt.expr, tt.size+1)
		}
	}

	// k and Ki must genuinely differ: 1000 < 1024 < 1100.
	si, iec := mustParse(t, "size > 1k"), mustParse(t, "size > 1Ki")
	m := mountinfo.Mount{Total: 1024}
	if !si.Match(m) {
		t.Error("1024 should exceed 1k (1000)")
	}
	if iec.Match(m) {
		t.Error("1024 should not exceed 1Ki (1024)")
	}
}

func TestSizeErrors(t *testing.T) {
	tests := []struct{ expr, want string }{
		{"size > 5X", `"X"`},
		{"size > 5m", `"m"`}, // lower-case m is not a unit; M is
		{"size > 5Kb", `"Kb"`},
		{"size > abc", `"abc"`},
		{"size > -5", `"-5"`},
		{"size > 99999999999999999999", "too large"},
		{"size > 20000P", "too large"},
	}
	for _, tt := range tests {
		wantErr(t, tt.expr, tt.want)
	}
}

func TestFractions(t *testing.T) {
	m := fixture() // use is exactly 0.9
	tests := []struct {
		expr string
		want bool
	}{
		// 90% and 0.9 are the same number, bit for bit.
		{"use = 90%", true},
		{"use = 0.9", true},
		// No epsilon: capacity exactly 0.9 is not > 0.9.
		{"use > 0.9", false},
		{"use > 90%", false},
		{"use >= 0.9", true},
		{"use >= 90%", true},
		{"use > 89%", true},
		{"use < 91%", true},
		{"use > 0%", true},
		{"use >= 0%", true},
		{"use < 100%", true},
		{"use <= 100%", true},
		{"use = 1", false},
		{"use <= 1", true},
		{"use < 1.0", true},
		{"use > 12.5%", true},
	}
	for _, tt := range tests {
		if got := mustParse(t, tt.expr).Match(m); got != tt.want {
			t.Errorf("Match(%q) = %v, want %v", tt.expr, got, tt.want)
		}
	}

	// The percent and decimal spellings must agree on arbitrary values, not
	// just the tidy ones: 33% must equal Used/(Used+Free) for 33/67.
	m33 := mountinfo.Mount{Used: 33, Free: 67}
	for _, e := range []string{"use = 33%", "use = 0.33"} {
		if !mustParse(t, e).Match(m33) {
			t.Errorf("%q did not match a 33%% mount", e)
		}
	}

	// Boundaries.
	empty, full := mountinfo.Mount{Used: 0, Free: 10}, mountinfo.Mount{Used: 10, Free: 0}
	if !mustParse(t, "use = 0%").Match(empty) {
		t.Error("use = 0% should match an empty filesystem")
	}
	if !mustParse(t, "use = 100%").Match(full) {
		t.Error("use = 100% should match a full filesystem")
	}
	if mustParse(t, "use = 0%").Match(full) || mustParse(t, "use = 100%").Match(empty) {
		t.Error("0% and 100% matched the wrong mount")
	}
}

func TestFractionErrors(t *testing.T) {
	// A bare number above 1 must name both accepted forms, computed from the
	// number the user typed.
	_, err := Parse("use > 90")
	if err == nil {
		t.Fatal("use > 90 parsed")
	}
	for _, want := range []string{"90%", "0.9", "offset 6"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("use > 90 error %q missing %q", err, want)
		}
	}
	_, err = Parse("iuse > 5")
	if err == nil || !strings.Contains(err.Error(), "5%") || !strings.Contains(err.Error(), "0.05") {
		t.Errorf("iuse > 5 error = %v, want mention of 5%% and 0.05", err)
	}
	tests := []struct{ expr, want string }{
		{"use > 1.5", "1.5"},
		{"use > abc", `"abc"`},
		{"use > %", `"%"`},
		{"use > 5%%", `"5%%"`},
		{"use > -1", `"-1"`},
		{"use > 9x%", `"9x%"`},
	}
	for _, tt := range tests {
		wantErr(t, tt.expr, tt.want)
	}
}

func TestCountErrors(t *testing.T) {
	for _, tt := range []struct{ expr, want string }{
		// A bare fractional count is not a number of inodes. 1.5M is fine
		// because it divides into whole inodes; 1.5 does not, and truncating
		// it to 1 would accept nonsense silently.
		{"inodes > 1.5", `"1.5"`},
		// 0.5k is 500 and fine; 1.0005k is 1000.5 and is not.
		{"inodes > 1.0005k", `"1.0005k"`},
		{"iused > x", `"x"`},
		{"inodes > 1Zi", `"Zi"`},
	} {
		wantErr(t, tt.expr, tt.want)
	}
}

// TestCountTakesUnitSuffixes covers the one suffix rule for every numeric
// field. APFS reports inode totals in the hundreds of millions, so a count
// that rejected `1M` would be a gratuitous surprise.
func TestCountTakesUnitSuffixes(t *testing.T) {
	m := mountinfo.Mount{
		Source: "/dev/disk3s5", MountPoint: "/", FSType: "apfs",
		Total: 1 << 40, Free: 1 << 39, Used: 1 << 39,
		InodesTotal: 388077051, InodesFree: 387590240, InodesUsed: 486811,
	}
	for _, tt := range []struct {
		expr string
		want bool
	}{
		{"inodes > 1M", true},        // 388M > 1,000,000
		{"inodes > 400M", false},     // 388M < 400,000,000
		{"iused < 1M", true},         // 486,811 < 1,000,000
		{"iused > 486810", true},     // plain integers still work
		{"inodes > 1.5M", true},      // fractional with a unit divides whole
		{"iused > 0.5k", true},       // 0.5k is 500 whole inodes
		{"ifree > 387M", true},       //
		{"inodes = 388077051", true}, // exact
		// k is 1000 and Ki is 1024, as everywhere else.
		{"iused > 486 & iused < 487k", true},
	} {
		e, err := Parse(tt.expr)
		if err != nil {
			t.Errorf("Parse(%q): %v", tt.expr, err)
			continue
		}
		if got := e.Match(m); got != tt.want {
			t.Errorf("%q matched = %v, want %v", tt.expr, got, tt.want)
		}
	}
}

func TestStrings(t *testing.T) {
	m := mountinfo.Mount{
		Source: "//user@nas.local/My Share", MountPoint: "/Volumes/My Share",
		FSType: "smbfs", Container: "disk3",
	}
	tests := []struct {
		expr string
		want bool
	}{
		{"type = smbfs", true},
		// = is exact and case-sensitive.
		{"type = SMBFS", false},
		{"type = smb", false},
		// ~ is substring and case-insensitive.
		{"type ~ SMB", true},
		{"type ~ smb", true},
		{"type ~ xyz", false},
		{`mount = "/Volumes/My Share"`, true},
		{`mount ~ "my share"`, true},
		{`mount = '/Volumes/My Share'`, true},
		{`mount ~ ' '`, true},
		// Bare words may contain _ - . / @ :
		// A bare word ends at the space, so this is the needle "/Volumes/My".
		{"mount ~ /Volumes/My", true},
		{"mount ~ /Volumes/Other", false},
		{"mount ~ /Volumes", true},
		{"source ~ user@nas.local", true},
		{"source ~ @nas.local", true},
		{"source ~ //user", true},
		{"source ~ a:b", false},
		{"container = disk3", true},
		{"container ~ disk", true},
		{"type != smbfs", false},
		{"type != apfs", true},
		// An empty needle matches everything, as strings.Contains does.
		{`type ~ ""`, true},
		{`type = ""`, false},
	}
	for _, tt := range tests {
		if got := mustParse(t, tt.expr).Match(m); got != tt.want {
			t.Errorf("Match(%q) = %v, want %v", tt.expr, got, tt.want)
		}
	}

	// Each bare-word character from the spec must lex inside a word.
	for _, w := range []string{"a_b", "a-b", "a.b", "a/b", "a@b", "a:b", "A1_-./@:"} {
		if _, err := Parse("type = " + w); err != nil {
			t.Errorf("bare word %q: %v", w, err)
		}
	}
	// A bare word stops at a combinator.
	e := mustParse(t, "type=a,type=b")
	if got := e.String(); got != "type = a & type = b" {
		t.Errorf("got %q", got)
	}
	// % is a fraction character, not a string one; it must be quoted.
	wantErr(t, "type = 50%", "quote it")
	if !mustParse(t, `type = "50%"`).Match(mountinfo.Mount{FSType: "50%"}) {
		t.Error(`quoted "50%" should match`)
	}
	// Digit-led bare words are strings in string fields.
	if !mustParse(t, "type = 9p").Match(mountinfo.Mount{FSType: "9p"}) {
		t.Error("type = 9p should match")
	}
	// A quoted string may contain operator characters.
	if !mustParse(t, `mount = "/a&b|c(d)"`).Match(mountinfo.Mount{MountPoint: "/a&b|c(d)"}) {
		t.Error("quoted operators should be literal")
	}
	// A quoted value is accepted for numeric fields as well.
	if !mustParse(t, `size > "1k"`).Match(mountinfo.Mount{Total: 2000}) {
		t.Error(`size > "1k" should work`)
	}
}

func TestBooleans(t *testing.T) {
	local, remote := mountinfo.Mount{Local: true}, mountinfo.Mount{}
	if !mustParse(t, "local").Match(local) || mustParse(t, "local").Match(remote) {
		t.Error("bare local wrong")
	}
	if mustParse(t, "!local").Match(local) || !mustParse(t, "!local").Match(remote) {
		t.Error("!local wrong")
	}
	if !mustParse(t, "!!local").Match(local) {
		t.Error("!!local should equal local")
	}
	// Booleans take no operator. The message must say so and show the fix.
	for _, expr := range []string{"local = true", "local > 1", "local ~ x", "local != 1", "local == local"} {
		wantErr(t, expr, "takes no operator")
	}
	// Lexing: ! must not swallow the = of a following operator or vice versa.
	wantErr(t, "!= local", "expected a field name")
}

func TestMatchTrueByDefault(t *testing.T) {
	var nilExpr *Expr
	for _, m := range []mountinfo.Mount{{}, fixture(), noInodes()} {
		if !nilExpr.Match(m) {
			t.Error("nil Expr must match everything")
		}
		if !(&Expr{}).Match(m) {
			t.Error("zero Expr must match everything")
		}
	}
	if nilExpr.Fields() != nil || (&Expr{}).Fields() != nil {
		t.Error("nil/zero Expr has no fields")
	}
	if nilExpr.String() != "" || (&Expr{}).String() != "" {
		t.Error("nil/zero Expr renders as empty")
	}
}

func TestUnknownInodeData(t *testing.T) {
	// A filesystem with no inode figures has InodesTotal == 0, so a naive
	// iuse comparison would read it as 0% used, and iused < 10 as true. Every
	// inode predicate must be false instead, whatever the operator.
	m := noInodes()
	if m.HasInodes() {
		t.Fatal("fixture should have no inodes")
	}
	exprs := []string{
		"inodes = 0", "inodes < 10", "inodes >= 0", "inodes != 5",
		"iused = 0", "iused < 10", "iused <= 0", "iused != 1",
		"ifree = 0", "ifree < 10", "ifree >= 0",
		"iuse = 0", "iuse < 10%", "iuse <= 0%", "iuse >= 0%", "iuse != 50%",
	}
	for _, s := range exprs {
		if mustParse(t, s).Match(m) {
			t.Errorf("%q matched a mount with no inode data", s)
		}
	}
	// Negation of an unknown is true; that is ordinary boolean logic and is
	// what lets "!(iuse > 90%)" keep inode-less mounts.
	if !mustParse(t, "!(iuse > 90%)").Match(m) {
		t.Error("!(iuse > 90%) should match a mount with no inode data")
	}
	// Other predicates on the same mount are unaffected.
	if !mustParse(t, "iuse > 90% | local").Match(m) {
		t.Error("local branch should still match")
	}
	// And with data present the same expressions do evaluate.
	if !mustParse(t, "iused < 300").Match(fixture()) {
		t.Error("iused < 300 should match the fixture")
	}
}

func TestUnknownCapacity(t *testing.T) {
	// Used+Free == 0 makes Capacity() return 0, indistinguishable from an
	// empty disk. use must be false rather than "0% used".
	m := mountinfo.Mount{Total: 100}
	for _, s := range []string{"use = 0%", "use < 50%", "use <= 0", "use != 90%"} {
		if mustParse(t, s).Match(m) {
			t.Errorf("%q matched a mount with unknown capacity", s)
		}
	}
	// A genuinely empty filesystem (Free > 0, Used == 0) is 0%.
	if !mustParse(t, "use = 0%").Match(mountinfo.Mount{Free: 100}) {
		t.Error("an empty filesystem should be 0% used")
	}
}

func TestFields(t *testing.T) {
	tests := []struct {
		expr string
		want []string
	}{
		{"local", []string{"local"}},
		{"size > 1G & use > 90% & local", []string{"size", "use", "local"}},
		// Deduplicated, first appearance wins.
		{"local | size > 1 | local | use > 50% | size < 9", []string{"local", "size", "use"}},
		// Fields under a negation are still referenced.
		{"!snapshot", []string{"snapshot"}},
		{"!(pseudo | !hidden)", []string{"pseudo", "hidden"}},
		// Nested parentheses.
		{"((local & (remote | (!bind & type = apfs))) | root)", []string{"local", "remote", "bind", "type", "root"}},
		// No reachability analysis: both branches report even though the
		// second can never matter.
		{"local | !local & pseudo", []string{"local", "pseudo"}},
		{"local & !local & hidden", []string{"local", "hidden"}},
	}
	for _, tt := range tests {
		if got := mustParse(t, tt.expr).Fields(); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Fields(%q) = %v, want %v", tt.expr, got, tt.want)
		}
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name, expr string
		want       []string // all must appear in the message
	}{
		{"empty", "", []string{"empty expression", "offset 0"}},
		{"blank", "   \t", []string{"empty expression"}},
		{"unknown field", "foo > 1", []string{`"foo"`, "offset 0", "known fields", "size", "container", "root"}},
		{"unknown field later", "local & bogus", []string{`"bogus"`, "offset 8", "known fields"}},
		{"field names are case sensitive", "Local", []string{`"Local"`, "known fields"}},
		{"string field ordering", "type > apfs", []string{`"type"`, "string", "offset 5", "= != ~"}},
		{"string field lt", "source <= x", []string{`"source"`, "string"}},
		{"numeric field match", "size ~ 5", []string{`"size"`, "bytes", "= != < <= > >="}},
		{"count field match", "inodes ~ 5", []string{`"inodes"`, "count"}},
		{"fraction field match", "use ~ 5%", []string{`"use"`, "fraction"}},
		{"bare field needs operator", "size", []string{`"size"`, "needs an operator", "end of expression", "offset 4"}},
		{"bare string field then and", "type & local", []string{`"type"`, "needs an operator", `"&"`}},
		{"unterminated double", `type = "apfs`, []string{"unterminated quoted string", "offset 7"}},
		{"unterminated single", `mount = 'abc`, []string{"unterminated quoted string", "offset 8"}},
		{"unterminated mismatched", `type = "apfs'`, []string{"unterminated quoted string"}},
		{"missing close paren", "(local", []string{"unbalanced parenthesis", `")"`, "offset 0", "end of expression"}},
		{"nested missing close", "(local & (remote)", []string{"unbalanced parenthesis", "offset 0"}},
		{"stray close paren", "local)", []string{"unbalanced parenthesis", `")"`, "offset 5"}},
		{"leading close paren", ")local", []string{`")"`, "offset 0"}},
		{"empty parens", "()", []string{`")"`, "offset 1", "expected a field name"}},
		{"trailing and", "local &", []string{"offset 7", "end of expression", "expected a field name"}},
		{"trailing comma", "local,", []string{"offset 6", "end of expression"}},
		{"trailing or", "local |", []string{"offset 7", "end of expression"}},
		{"trailing not", "local & !", []string{"offset 9", "end of expression"}},
		{"leading and", "& local", []string{"offset 0", `"&"`, "expected a field name"}},
		{"double and", "local & & remote", []string{"offset 8", `"&"`}},
		{"trailing operator", "use >", []string{"offset 5", "expected a value", `">"`, "end of expression"}},
		{"operator then and", "size > & local", []string{"expected a value", `"&"`, "offset 7"}},
		{"operator then paren", "size > )", []string{"expected a value", `")"`}},
		{"two words", "local remote", []string{`"remote"`, "offset 6", "expected"}},
		{"value then word", "size > 1G extra", []string{`"extra"`, "offset 10"}},
		{"bad character", "local # x", []string{`'#'`, "offset 6"}},
		{"bad character in value", "type = a$", []string{"offset 8", `'$'`}},
		{"lone operator", "=", []string{"offset 0", `"="`, "expected a field name"}},
		{"double operator", "size > > 1", []string{"expected a value", `">"`, "offset 7"}},
		{"&& is not an operator", "local && remote", []string{"offset 7", `"&"`}},
		{"offset counts bytes", "type = \"é\" & nope", []string{"offset 14", `"nope"`}},
	}
	for _, tt := range tests {
		_, err := Parse(tt.expr)
		if err == nil {
			t.Errorf("%s: Parse(%q) succeeded", tt.name, tt.expr)
			continue
		}
		for _, w := range tt.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: Parse(%q) error %q missing %q", tt.name, tt.expr, err, w)
			}
		}
		if !strings.Contains(err.Error(), "offset ") {
			t.Errorf("%s: error %q does not name an offset", tt.name, err)
		}
	}
}

// wantErr asserts that expr fails to parse with a message containing both want
// the given text.
func wantErr(t *testing.T, expr, want string) {
	t.Helper()
	_, err := Parse(expr)
	if err == nil {
		t.Errorf("Parse(%q) succeeded, want an error mentioning %q", expr, want)
		return
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("Parse(%q) error %q does not mention %q", expr, err, want)
	}
}

func TestUnknownFieldListsEveryKnownField(t *testing.T) {
	_, err := Parse("nope")
	if err == nil {
		t.Fatal("expected error")
	}
	for _, f := range fieldList {
		if !strings.Contains(err.Error(), f.name) {
			t.Errorf("error does not list field %q: %v", f.name, err)
		}
	}
	if len(fieldList) != 20 {
		t.Errorf("fieldList has %d fields, DESIGN.md specifies 20", len(fieldList))
	}
}

func TestOperatorErrorListsAcceptedOperators(t *testing.T) {
	_, err := Parse("type > apfs")
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{`"type"`, "string", "=", "!=", "~", `">"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err, want)
		}
	}
	// It must not offer operators the field does not take.
	if strings.Contains(err.Error(), "<=") {
		t.Errorf("error offers an ordering operator for a string field: %v", err)
	}
}

func TestQuotedStringIsOneToken(t *testing.T) {
	// A quoted value containing a comma must not split the conjunction.
	e := mustParse(t, `mount = "a,b" , local`)
	if got := e.String(); got != `mount = "a,b" & local` {
		t.Errorf("got %q", got)
	}
}

func TestMatcherShape(t *testing.T) {
	// mountinfo declares Matcher; *Expr must satisfy it without the packages
	// importing each other in a cycle.
	var _ interface {
		Match(mountinfo.Mount) bool
		Fields() []string
	} = (*Expr)(nil)
}
