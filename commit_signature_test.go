package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseCommitSignature(t *testing.T) {
	cases := []struct {
		name  string
		code  string
		want  SignatureStatus
		label string
	}{
		{"none", "N", SignatureNone, "未签名"},
		{"good", "G", SignatureGood, "签名有效"},
		{"bad", "B", SignatureBad, "签名无效"},
		{"untrusted", "U", SignatureUntrusted, "签名有效，但签名者未受信任"},
		{"cannot check", "E", SignatureCheckFailed, "无法检查签名"},
		{"expired signature", "X", SignatureExpired, "签名已过期"},
		{"expired key", "Y", SignatureKeyExpired, "签名者密钥已过期"},
		{"revoked key", "R", SignatureRevoked, "签名者密钥已吊销"},
		{"unknown code", "?", SignatureUnknown, "未知签名状态"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			data := []byte(tt.code + "\x00 Signer One \x00 SHA256:abc \x00")
			got, err := parseCommitSignature(data)
			if err != nil {
				t.Fatalf("parseCommitSignature: %v", err)
			}
			want := CommitSignature{Status: tt.want, Signer: "Signer One", Fingerprint: "SHA256:abc"}
			if got != want {
				t.Fatalf("signature = %+v, want %+v", got, want)
			}
			if label := signatureStatusLabel(got.Status); label != tt.label {
				t.Fatalf("label(%+v) = %q, want %q", got.Status, label, tt.label)
			}
		})
	}
	for _, data := range [][]byte{
		nil,
		[]byte("G\x00signer\x00"),
		[]byte("G\x00signer\x00fp\x00extra\x00"),
		[]byte("\x00signer\x00fp\x00"),
		[]byte("GG\x00signer\x00fp\x00"),
	} {
		if got, err := parseCommitSignature(data); err == nil {
			t.Fatalf("parseCommitSignature(%q) = %+v, want error", data, got)
		}
	}
	for _, tt := range []struct {
		name string
		data string
		want bool
	}{
		{"pgp signature header", "tree abc\nparent def\ngpgsig -----BEGIN PGP SIGNATURE-----\n abc\n\nmessage\ngpgsig fake\n", true},
		{"sha256 signature header", "tree abc\ngpgsig-sha256 -----BEGIN SSH SIGNATURE-----\n abc\n\nmessage\n", true},
		{"message only", "tree abc\nauthor x\n\nmessage\ngpgsig fake\n", false},
		{"unsigned", "tree abc\nauthor x\n\n", false},
	} {
		got, err := commitHasSignatureHeader([]byte(tt.data))
		if err != nil || got != tt.want {
			t.Fatalf("%s: commitHasSignatureHeader = %v, %v; want %v", tt.name, got, err, tt.want)
		}
	}
	if _, err := commitHasSignatureHeader([]byte("tree abc\nauthor x")); err == nil {
		t.Fatal("unterminated commit header was not rejected")
	}
}

func TestSignatureSummary(t *testing.T) {
	cases := []struct {
		name string
		sig  CommitSignature
		want string
	}{
		{"none", CommitSignature{Status: SignatureNone, Signer: "ignored", Fingerprint: "ignored"}, "签名： 未签名"},
		{"good", CommitSignature{Status: SignatureGood, Signer: "Signer One", Fingerprint: "SHA256:abc"},
			"签名： 签名有效 · 签名者：Signer One · 密钥指纹：SHA256:abc"},
		{"untrusted without signer", CommitSignature{Status: SignatureUntrusted, Fingerprint: "SHA256:abc"},
			"签名： 签名有效，但签名者未受信任 · 密钥指纹：SHA256:abc"},
		{"bad", CommitSignature{Status: SignatureBad}, "签名： 签名无效"},
		{"cannot check", CommitSignature{Status: SignatureCheckFailed}, "签名： 无法检查签名"},
		{"expired", CommitSignature{Status: SignatureExpired, Signer: "Signer One"}, "签名： 签名已过期 · 签名者：Signer One"},
		{"expired key", CommitSignature{Status: SignatureKeyExpired}, "签名： 签名者密钥已过期"},
		{"revoked key", CommitSignature{Status: SignatureRevoked, Fingerprint: "SHA256:abc"},
			"签名： 签名者密钥已吊销 · 密钥指纹：SHA256:abc"},
		{"unverified", CommitSignature{Status: SignatureUnverified}, "签名： 已签名，但无法验证（请检查 Git 签名校验配置）"},
		{"unknown", CommitSignature{Status: SignatureUnknown}, "签名： 未知签名状态"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := signatureSummary(tt.sig); got != tt.want {
				t.Fatalf("summary = %q, want %q", got, tt.want)
			}
		})
	}
}

const testSignerEmail = "signer@example.com"

func testGitStdin(t *testing.T, dir string, stdin []byte, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Stdin = bytes.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// newSSHSignedRepo signs one real commit with a throwaway Ed25519 key and
// trusts it through the repository-local allowedSignersFile.
func newSSHSignedRepo(t *testing.T) (*gitRunner, RepoInfo, Commit) {
	t.Helper()
	ctx := context.Background()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skipf("ssh-keygen is unavailable for signed commit fixture: %v", err)
	}
	g := newGitRunner()
	root := newTestRepo(t)
	if err := ensureGit(ctx, g); err != nil {
		t.Fatal(err)
	}
	if g.verMajor < 2 || (g.verMajor == 2 && g.verMinor < 34) {
		t.Skipf("git %s does not support SSH signing for this fixture", g.version)
	}
	rr, err := openRepo(ctx, g, root)
	if err != nil {
		t.Fatal(err)
	}
	keyDir := t.TempDir()
	keyPath := filepath.Join(keyDir, "id_ed25519")
	out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", keyPath, "-C", testSignerEmail).CombinedOutput()
	if err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	pub, err := os.ReadFile(keyPath + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(pub))
	if len(fields) < 2 {
		t.Fatalf("malformed public key: %q", pub)
	}
	allowed := filepath.Join(keyDir, "allowed_signers")
	if err := os.WriteFile(allowed, []byte(testSignerEmail+" "+fields[0]+" "+fields[1]+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	testGit(t, root, "config", "gpg.format", "ssh")
	testGit(t, root, "config", "user.signingkey", keyPath+".pub")
	testGit(t, root, "config", "gpg.ssh.allowedSignersFile", allowed)
	writeTestFile(t, root, "signed.txt", "signed\n")
	testGit(t, root, "add", "--", "signed.txt")
	testGit(t, root, "commit", "-S", "-qm", "signed commit")
	model, err := loadLog(ctx, newGitRunner(), rr, "HEAD", 400, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Commits) == 0 {
		t.Fatal("signed log returned no commits")
	}
	return g, rr, model.Commits[0].Commit
}

func TestLoadCommitDetailSignatureStates(t *testing.T) {
	ctx := context.Background()
	g, rr, signed := newSSHSignedRepo(t)
	rootModel, err := loadLog(ctx, newGitRunner(), rr, "HEAD~1", 400, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(rootModel.Commits) != 1 {
		t.Fatalf("root log returned %d commits", len(rootModel.Commits))
	}
	rootDetail, err := loadCommitDetail(ctx, g, rr, rootModel.Commits[0].Commit)
	if err != nil {
		t.Fatal(err)
	}
	if rootDetail.Signature != (CommitSignature{}) {
		t.Fatalf("unsigned detail signature = %+v", rootDetail.Signature)
	}
	if !reflect.DeepEqual(rootDetail.Files, []FileChange{{Status: 'A', Path: "seed.txt"}}) {
		t.Fatalf("unsigned detail files = %#v", rootDetail.Files)
	}

	testGit(t, rr.Root, "config", "log.showSignature", "true")
	good, err := loadCommitDetail(ctx, g, rr, signed)
	if err != nil {
		t.Fatalf("signed detail with log.showSignature=true: %v", err)
	}
	if good.Signature.Status != SignatureGood || good.Signature.Signer != testSignerEmail ||
		!strings.HasPrefix(good.Signature.Fingerprint, "SHA256:") {
		t.Fatalf("good signature = %+v", good.Signature)
	}
	if !reflect.DeepEqual(good.Files, []FileChange{{Status: 'A', Path: "signed.txt"}}) {
		t.Fatalf("good detail files = %#v", good.Files)
	}

	raw := testGitBytes(t, rr.Root, "cat-file", "commit", signed.Hash)
	tampered := append(append([]byte{}, raw...), []byte("\ncorrupt after signing\n")...)
	badHash := testGitStdin(t, rr.Root, tampered, "hash-object", "-t", "commit", "-w", "--stdin")
	badCommit := signed
	badCommit.Hash = badHash
	bad, err := loadCommitDetail(ctx, g, rr, badCommit)
	if err != nil {
		t.Fatal(err)
	}
	if bad.Signature.Status != SignatureBad {
		t.Fatalf("tampered signature = %+v", bad.Signature)
	}
	if !reflect.DeepEqual(bad.Files, good.Files) {
		t.Fatalf("bad detail files = %#v, want %#v", bad.Files, good.Files)
	}

	emptyAllowed := filepath.Join(t.TempDir(), "allowed_signers")
	if err := os.WriteFile(emptyAllowed, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	testGit(t, rr.Root, "config", "gpg.ssh.allowedSignersFile", emptyAllowed)
	untrusted, err := loadCommitDetail(ctx, g, rr, signed)
	if err != nil {
		t.Fatal(err)
	}
	if untrusted.Signature.Status != SignatureUntrusted {
		t.Fatalf("untrusted signature = %+v", untrusted.Signature)
	}
	if untrusted.Signature.Fingerprint != good.Signature.Fingerprint {
		t.Fatalf("untrusted fingerprint = %q, want %q", untrusted.Signature.Fingerprint, good.Signature.Fingerprint)
	}

	testGit(t, rr.Root, "config", "--unset", "gpg.ssh.allowedSignersFile")
	unverified, err := loadCommitDetail(ctx, g, rr, signed)
	if err != nil {
		t.Fatal(err)
	}
	if unverified.Signature.Status != SignatureUnverified {
		t.Fatalf("signed commit without allowedSignersFile = %+v, want unverified", unverified.Signature)
	}
}

func TestLoadHistoryIgnoresLogShowSignatureConfig(t *testing.T) {
	ctx := context.Background()
	g, rr, signed := newSSHSignedRepo(t)
	testGit(t, rr.Root, "config", "log.showSignature", "true")
	model, err := loadHistory(ctx, g, rr, HistoryQuery{Scope: HistoryRef, Ref: signed.Hash}, 400, 1)
	if err != nil {
		t.Fatalf("loadHistory with log.showSignature=true: %v", err)
	}
	if len(model.Commits) == 0 || model.Commits[0].Hash != signed.Hash || model.Commits[0].Subject != "signed commit" {
		t.Fatalf("history with log.showSignature=true = %#v", model.Commits)
	}
}
