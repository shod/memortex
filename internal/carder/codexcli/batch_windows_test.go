package codexcli

import "testing"

func TestBatchCommandLine(t *testing.T) {
	got := batchCommandLine(`C:\Users\First Last\npm\codex.cmd`, []string{"exec", "--output-schema", `C:\a b\schema.json`})
	want := `/d /s /c ""C:\Users\First Last\npm\codex.cmd" exec --output-schema "C:\a b\schema.json""`
	if got != want {
		t.Errorf("batchCommandLine() = %s\nwant %s", got, want)
	}
}

func TestUnsafeForCmd(t *testing.T) {
	for _, arg := range []string{`a"b`, "a%b", "a^b", "a&b", "a|b", "a<b", "a>b", "a!b", "a\nb", "a\rb", "a\tb", "a\x00b"} {
		if !unsafeForCmd(arg) {
			t.Errorf("unsafeForCmd(%q) = false, want true", arg)
		}
	}
	for _, arg := range []string{"--json", `C:\a b (x)\schema.json`, "gpt-5.2-codex"} {
		if unsafeForCmd(arg) {
			t.Errorf("unsafeForCmd(%q) = true, want false", arg)
		}
	}
}
