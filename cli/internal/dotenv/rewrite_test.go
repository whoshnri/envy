package dotenv

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
)

func rewrite(t *testing.T, in string, edits ...Edit) (string, []Result) {
	t.Helper()
	var out bytes.Buffer
	res, err := Rewrite(strings.NewReader(in), &out, edits)
	if err != nil {
		t.Fatalf("Rewrite: %v", err)
	}
	return out.String(), res
}

func set(k, v string) Edit     { return Edit{Key: k, Value: []byte(v), Mode: Upsert} }
func replace(k, v string) Edit { return Edit{Key: k, Value: []byte(v), Mode: ReplaceOnly} }

func TestRewrite(t *testing.T) {
	tests := []struct {
		name string
		in   string
		edit Edit
		want string
		out  Outcome
	}{
		{"update simple", "A=1\nB=2\n", set("A", "9"), "A=9\nB=2\n", Updated},
		{"append", "A=1\n", set("B", "2"), "A=1\nB=2\n", Added},
		{"append no trailing newline", "A=1", set("B", "2"), "A=1\nB=2\n", Added},
		{"append to empty", "", set("A", "1"), "A=1\n", Added},
		{"replace missing", "A=1\n", replace("B", "2"), "A=1\n", Missing},
		{"preserves comments and blanks",
			"# header\n\nA=1 # inline\n  # indented\nB=2\n", set("A", "x"),
			"# header\n\nA=x # inline\n  # indented\nB=2\n", Updated},
		{"export prefix", "export A=1\n", set("A", "2"), "export A=2\n", Updated},
		{"spaces around =", "A = 1\n", set("A", "2"), "A = 2\n", Updated},
		{"double quoted", `A="old value"` + "\n", set("A", "new"), "A=new\n", Updated},
		{"single quoted with comment", "A='old' # keep\n", set("A", "n"), "A=n # keep\n", Updated},
		{"multiline quoted",
			"A=1\nKEY=\"-----BEGIN\nabc\n-----END\"\nB=2\n", set("KEY", "short"),
			"A=1\nKEY=short\nB=2\n", Updated},
		{"escaped quote stays inside", `A="a\"b" # c` + "\nB=1\n", set("A", "z"), "A=z # c\nB=1\n", Updated},
		{"hash without space is value", "URL=http://x/#frag\n", set("URL", "y"), "URL=y\n", Updated},
		{"empty value with comment", "A= # note\n", set("A", "v"), "A= v # note\n", Updated},
		{"empty value", "A=\n", set("A", "v"), "A=v\n", Updated},
		{"crlf preserved", "A=1\r\nB=2\r\n", set("A", "3"), "A=3\r\nB=2\r\n", Updated},
		{"crlf append", "A=1\r\n", set("C", "3"), "A=1\r\nC=3\r\n", Added},
		{"duplicates all updated", "A=1\nA=2\n", set("A", "3"), "A=3\nA=3\n", Updated},
		{"unparseable line kept", "garbage line\nA=1\n", set("A", "2"), "garbage line\nA=2\n", Updated},
		{"prefix key not matched", "AB=1\n", set("A", "2"), "AB=1\nA=2\n", Added},
		{"quotes when needed", "A=1\n", set("A", "has space"), "A='has space'\n", Updated},
		{"dollar is single quoted", "A=1\n", set("A", "p$ss"), "A='p$ss'\n", Updated},
		{"newline is double quoted", "A=1\n", set("A", "l1\nl2"), "A=\"l1\\nl2\"\n", Updated},
		{"single quote is double quoted", "A=1\n", set("A", `it's "x"`), `A="it's \"x\""` + "\n", Updated},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, res := rewrite(t, tc.in, tc.edit)
			if got != tc.want {
				t.Errorf("output\n got: %q\nwant: %q", got, tc.want)
			}
			if res[0].Outcome != tc.out {
				t.Errorf("outcome = %v, want %v", res[0].Outcome, tc.out)
			}
		})
	}
}

func TestRewriteMultipleEdits(t *testing.T) {
	got, res := rewrite(t, "A=1\nB=2\n", set("B", "x"), set("C", "y"), set("D", "z"))
	if want := "A=1\nB=x\nC=y\nD=z\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if res[0].Outcome != Updated || res[1].Outcome != Added || res[2].Outcome != Added {
		t.Fatalf("results %+v", res)
	}
}

func TestRewriteRejects(t *testing.T) {
	for _, edits := range [][]Edit{
		{set("1BAD", "v")},
		{set("BAD KEY", "v")},
		{set("", "v")},
		{set("A", "v"), set("A", "w")},
		{set("A", "nul\x00")},
	} {
		if _, err := Rewrite(strings.NewReader(""), &bytes.Buffer{}, edits); err == nil {
			t.Errorf("expected error for %+v", edits)
		}
	}
}

func TestUnterminatedQuoteDoesNotLeakValue(t *testing.T) {
	_, err := Rewrite(strings.NewReader("A=1\nSECRET=\"hunter2\n"), &bytes.Buffer{}, []Edit{set("A", "2")})
	var se *SyntaxError
	if !errors.As(err, &se) || se.Line != 2 || se.Key != "SECRET" {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("error message leaks value: %v", err)
	}
}

func TestKeys(t *testing.T) {
	keys, err := Keys(strings.NewReader("# c\nA=1\nexport B='x'\nM=\"a\nb\"\nA=2\n\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"A", "B", "M"}; !slices.Equal(keys, want) {
		t.Fatalf("got %v want %v", keys, want)
	}
}

func TestLongLine(t *testing.T) {
	long := strings.Repeat("x", 1<<20)
	got, _ := rewrite(t, "BIG="+long+"\nA=1\n", set("A", "2"))
	if got != "BIG="+long+"\nA=2\n" {
		t.Fatal("long line not passed through intact")
	}
}
