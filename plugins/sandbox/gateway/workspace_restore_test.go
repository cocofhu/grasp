package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runRestoreCommand(ctx context.Context, command string, stdin io.Reader) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "bash", "-c", command)
	cmd.Stdin = stdin
	return cmd.CombinedOutput()
}

func restoreFixture(t *testing.T) (root string, data, archive []byte) {
	t.Helper()
	home := t.TempDir()
	src := filepath.Join(home, "workspace")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, "source"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "source", "original"), []byte("base"), 0600); err != nil {
		t.Fatal(err)
	}
	data = make([]byte, 400000)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(src, name), data[i*200000:(i+1)*200000], 0600); err != nil {
			t.Fatal(err)
		}
	}
	archive, err := exec.CommandContext(t.Context(), "tar", "-C", home, "-czf", "-", "source", "workspace/a", "workspace/b").Output()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(t.TempDir(), "workspace"), data, archive
}

func checkRestoredFile(t *testing.T, root, name string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(root, name))
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("%s: got %d bytes, want %d matching bytes, error %v", name, len(got), len(want), err)
	}
}

// Start the real interpreter but hold its stdin past the caller's loss of
// contact. No sleep or scheduling assumption determines when it can commit.
func delayedRestore(t *testing.T, root string, archive []byte, phase string) func() error {
	t.Helper()
	var finish func() error
	disconnected := errors.New("lost contact")
	sb := Sandbox{WorkspaceDir: root}
	sb.Executor = func(ctx context.Context, command string, in io.Reader) ([]byte, error) {
		if strings.Contains(command, "'discard'") {
			return nil, disconnected
		}
		if !strings.Contains(command, "'"+phase+"'") {
			return runRestoreCommand(ctx, command, in)
		}
		cmd := exec.CommandContext(ctx, "bash", "-c", command)
		pipe, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		finish = func() error {
			_, writeErr := io.Copy(pipe, in)
			closeErr := pipe.Close()
			err := cmd.Wait()
			if writeErr != nil || closeErr != nil {
				t.Fatal("failed to deliver delayed script", writeErr, closeErr)
			}
			return err
		}
		t.Cleanup(func() {
			if cmd.ProcessState == nil {
				_ = pipe.Close()
				_ = cmd.Wait()
			}
		})
		return nil, disconnected
	}
	if err := sb.RestoreWorkspace(t.Context(), "point", bytes.NewReader(archive)); !errors.Is(err, disconnected) || finish == nil {
		t.Fatalf("did not interrupt %s: %v", phase, err)
	}
	return finish
}

func TestRestoreTransactionLateCompletion(t *testing.T) {
	root, data, archive := restoreFixture(t)
	prepare := delayedRestore(t, root, archive, "prepare")
	publish := delayedRestore(t, root, archive, "publish")
	first := onlyRestoreStage(t, root)
	checkRestoredFile(t, filepath.Join(first, "ready"), "b", data[200000:])

	// Simulate loss of the cleanup request too, leaving the truncated
	// extraction on disk while the previous processes receive their stdin.
	sb := Sandbox{WorkspaceDir: root}
	var discard string
	sb.Executor = func(ctx context.Context, command string, in io.Reader) ([]byte, error) {
		if strings.Contains(command, "'discard'") {
			discard = command
			return nil, errors.New("disconnected")
		}
		return runRestoreCommand(ctx, command, in)
	}
	if err := sb.RestoreWorkspace(t.Context(), "point", bytes.NewReader(archive[:len(archive)*2/3])); err == nil || discard == "" {
		t.Fatal("expected an interrupted extraction")
	}
	second := onlyRestoreStage(t, root)
	partial := filepath.Join(second, "partial", "workspace", "b")
	stat, err := os.Stat(partial)
	if err != nil || first == second || stat.Size() == 0 || stat.Size() >= 200000 {
		t.Fatal("missing distinct partial extraction", stat, err)
	}
	t.Logf("second file stopped at %d of 200000 bytes", stat.Size())
	if prepare() == nil || publish() == nil {
		t.Fatal("late operation accepted against a replacement stage")
	}
	// Even a completion naming the current attempt cannot bless a failed tar.
	completion := strings.Replace(discard, "'discard'", "'publish'", 1)
	if _, err := runRestoreCommand(t.Context(), completion, strings.NewReader(restoreWorkspaceScript)); err == nil {
		t.Fatal("accepted incomplete extraction")
	}
	if after, err := os.Stat(partial); err != nil || !os.SameFile(stat, after) || onlyRestoreStage(t, root) != second {
		t.Fatal("late operation changed the replacement stage")
	}
	testCompletedRestore(t, root, data, archive, discard)
}

func onlyRestoreStage(t *testing.T, root string) string {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), ".grasp-restore-") {
		t.Fatal("unexpected workspace contents", entries, err)
	}
	return filepath.Join(root, entries[0].Name())
}

func testCompletedRestore(t *testing.T, root string, data, archive []byte, oldDiscard string) {
	t.Helper()
	var completion string
	sb := Sandbox{WorkspaceDir: root}
	sb.Executor = func(ctx context.Context, command string, in io.Reader) ([]byte, error) {
		if strings.Contains(command, "'publish'") {
			completion = command
			if _, err := runRestoreCommand(ctx, oldDiscard, strings.NewReader(restoreWorkspaceScript)); err != nil {
				t.Fatal(err)
			}
		}
		return runRestoreCommand(ctx, command, in)
	}
	if err := sb.RestoreWorkspace(t.Context(), "point", bytes.NewReader(archive)); err != nil || completion == "" {
		t.Fatal("clean retry did not publish", err)
	}
	checkRestoredFile(t, root, "a", data[:200000])
	checkRestoredFile(t, root, "b", data[200000:])
	if err := os.WriteFile(filepath.Join(root, "b"), []byte("new edit"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "a")); err != nil {
		t.Fatal(err)
	}
	out, err := runRestoreCommand(t.Context(), completion, strings.NewReader(restoreWorkspaceScript))
	if err != nil || strings.TrimSpace(string(out)) != "installed" {
		t.Fatal("repeat completion failed", err)
	}
	sb.Executor = runRestoreCommand
	if err := sb.RestoreWorkspace(t.Context(), "point", bytes.NewReader(archive)); err != nil {
		t.Fatal(err)
	}
	checkRestoredFile(t, root, "b", []byte("new edit"))
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 1 {
		t.Fatal("retry resurrected a deletion or left a stage", entries, err)
	}
}

func TestRestoreTransactionAbort(t *testing.T) {
	_, _, archive := restoreFixture(t)
	for _, cause := range []string{"source edit", "truncated", "canceled", "prepare reply lost", "user edit", "receipt failure"} {
		t.Run(cause, func(t *testing.T) {
			checkRestoreAbort(t, archive, cause)
		})
	}
}

func checkRestoreAbort(t *testing.T, archive []byte, cause string) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	root := t.TempDir()
	sb := Sandbox{WorkspaceDir: root}
	sb.Executor = func(ctx context.Context, command string, in io.Reader) ([]byte, error) {
		if cause == "receipt failure" && strings.Contains(command, "'publish'") {
			// Fail the final receipt replacement after both real renames.
			const fault = `import os
replace = os.replace
def fail_install(src, dst):
    if Path(src).read_text() == "installed":
        assert (root.with_name("source") / "original").exists()
        assert (root / "a").exists() and (root / "b").exists()
        raise OSError("cannot persist installation")
    replace(src, dst)
os.replace = fail_install
`
			in = io.MultiReader(strings.NewReader(fault), in)
		}
		out, err := runRestoreCommand(ctx, command, in)
		switch {
		case err != nil:
			return out, err
		case cause == "prepare reply lost" && strings.Contains(command, "'prepare'"):
			return nil, errors.New("lost reply")
		case cause == "canceled" && strings.Contains(command, "-xzf"):
			cancel()
		case cause == "source edit" && strings.Contains(command, "-xzf"):
			if err := os.WriteFile(filepath.Join(filepath.Dir(root), "source", "original"), []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
		case cause == "user edit" && strings.Contains(command, "-xzf"):
			if err := os.WriteFile(filepath.Join(root, "b"), []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		return out, nil
	}
	if cause == "truncated" {
		archive = archive[:len(archive)*2/3]
	}
	err := sb.RestoreWorkspace(ctx, "point", bytes.NewReader(archive))
	if err == nil || cause == "canceled" && !errors.Is(err, context.Canceled) {
		t.Fatal("restore should abort", err)
	}
	if cause == "receipt failure" && !strings.Contains(err.Error(), "cannot persist installation") {
		t.Fatal("did not reach receipt replacement", err)
	}
	source := filepath.Join(filepath.Dir(root), "source")
	if cause == "source edit" {
		checkRestoredFile(t, source, "original", []byte("keep"))
	} else if entries, err := os.ReadDir(source); err != nil || len(entries) != 0 {
		t.Fatal("aborted restore changed source", entries, err)
	}
	want := 0
	if cause == "user edit" {
		checkRestoredFile(t, root, "b", []byte("keep"))
		want = 1
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != want {
		t.Fatal("aborted restore changed workspace contents", entries, err)
	}
	if cause == "receipt failure" {
		sb.Executor = runRestoreCommand
		if err := sb.RestoreWorkspace(t.Context(), "point", bytes.NewReader(archive)); err != nil {
			t.Fatal("could not retry after rollback", err)
		}
	}
}

func TestRestoreTransactionResume(t *testing.T) {
	root, data, archive := restoreFixture(t)
	finish := delayedRestore(t, root, archive, "publish")
	// Recreate the durable boundary after one entry has been moved.
	stage := onlyRestoreStage(t, root)
	receipts, err := filepath.Glob(root + ".grasp-restore-*")
	if err != nil || len(receipts) != 1 {
		t.Fatal("missing receipt", err)
	}
	state, err := os.ReadFile(receipts[0])
	if err != nil || !bytes.HasPrefix(state, []byte("extracting ")) {
		t.Fatal("missing attempt", err)
	}
	state = bytes.Replace(state, []byte("extracting "), []byte("publishing "), 1)
	if err := os.WriteFile(receipts[0], state, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(stage, "ready", "a"), filepath.Join(root, "a")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("edited"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := finish(); err == nil {
		t.Fatal("conflicting edit did not block publication")
	}
	checkRestoredFile(t, root, "b", []byte("edited"))
	if err := os.Remove(filepath.Join(root, "b")); err != nil {
		t.Fatal(err)
	}
	sb := Sandbox{WorkspaceDir: root, Executor: runRestoreCommand}
	if err := sb.RestoreWorkspace(t.Context(), "point", bytes.NewReader(nil)); err != nil {
		t.Fatal(err)
	}
	checkRestoredFile(t, filepath.Join(filepath.Dir(root), "source"), "original", []byte("base"))
	checkRestoredFile(t, root, "a", []byte("edited"))
	checkRestoredFile(t, root, "b", data[200000:])
}

func TestRestoreTransactionActiveExtraction(t *testing.T) {
	root, data, archive := restoreFixture(t)
	tar, err := exec.LookPath("tar")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	sb := Sandbox{WorkspaceDir: root}
	var discard string
	sb.Executor = func(ctx context.Context, command string, in io.Reader) ([]byte, error) {
		if strings.Contains(command, "'prepare'") {
			discard = strings.Replace(command, "'prepare'", "'discard'", 1)
		}
		if !strings.Contains(command, "-xzf") {
			return runRestoreCommand(ctx, command, in)
		}
		// Run cleanup in a competing process exactly when the extractor
		// hands stdin to tar. Even the right attempt has to yield here.
		shim := "#!/bin/sh\n" + discard + " <<'PY'\n" + restoreWorkspaceScript +
			"\nPY\nexec " + ShellQuote(tar) + " \"$@\"\n"
		if err := os.WriteFile(filepath.Join(bin, "tar"), []byte(shim), 0700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, "bash", "-c", command)
		cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
		cmd.Stdin = in
		out, err := cmd.CombinedOutput()
		if !strings.Contains(string(out), "workspace restore is busy") {
			t.Fatal("extraction was not protected", string(out), err)
		}
		return out, err
	}
	if err := sb.RestoreWorkspace(t.Context(), "point", bytes.NewReader(archive)); err != nil {
		t.Fatal(err)
	}
	checkRestoredFile(t, root, "b", data[200000:])
}
