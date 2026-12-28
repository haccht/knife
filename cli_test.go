package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run the real entry point in a subprocess so go-flags sees the original argv.
func TestMain(m *testing.M) {
	if os.Getenv("KNIFE_TEST_CLI") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestCLISelectorAndFileArgs(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range []string{"1", "2", "1+2", "$2", "user@host.txt", "-1", "--help", "rows.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("file right\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"numeric selectors", []string{"1", "2"}, "stdin left\n"},
		{"implicit file", []string{"1", "rows.txt"}, "file\n"},
		{"relative path", []string{"1", "./2"}, "file\n"},
		{"numeric filename", []string{"1", "--", "2"}, "file\n"},
		{"expression filename", []string{"1", "--", "1+2"}, "file\n"},
		{"multiple files", []string{"1", "--", "$2", "user@host.txt", "-1", "--help"}, "file\nfile\nfile\nfile\n"},
		{"negative selector", []string{"-1", "--", "user@host.txt"}, "right\n"},
		{"leading option terminator", []string{"--", "-1"}, "left\n"},
		{"options and stdin", []string{"-O", ",", "1:2", "--", "-", "2"}, "stdin,left\nfile,right\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(exe, tc.args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "KNIFE_TEST_CLI=1")
			cmd.Stdin = strings.NewReader("stdin left\n")
			out, err := cmd.CombinedOutput()
			if err != nil || string(out) != tc.want {
				t.Fatalf("knife %q: got %q, err %v, want %q", tc.args, out, err, tc.want)
			}
		})
	}
}
