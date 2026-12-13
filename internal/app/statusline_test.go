package app

import "testing"

func TestExtractTerminalStatusLine(t *testing.T) {
	agyScreen := "some reply\n────\n[Gemini 4 Neon (Medium)] | auto | pc2_cmd\nCtx: 23% | 5h: 5% (4h 22m) | 7d: 39% (2d 21h)\n"
	if got, want := ExtractTerminalStatusLine(agyScreen), "Ctx: 23% | 5h: 5% (4h 22m) | 7d: 39% (2d 21h)"; got != want {
		t.Fatalf("agy status = %q, want %q", got, want)
	}

	claudeScreen := "done\n  [Opus 5.5] ██░░░░ 36% | 5h: 3% (3h 41m) | 7d: 87% (1d 1h)\n  ⏵⏵ auto mode on\n"
	if got, want := ExtractTerminalStatusLine(claudeScreen), "[Opus 5.5] ██░░░░ 36% | 5h: 3% (3h 41m) | 7d: 87% (1d 1h)"; got != want {
		t.Fatalf("claude status = %q, want %q", got, want)
	}

	plainScreen := "All tests pass 100%.\n❯\n"
	if got := ExtractTerminalStatusLine(plainScreen); got != "" {
		t.Fatalf("plain screen = %q, want empty", got)
	}
}
