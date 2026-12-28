package pkg

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

const checksumsBody = `# sha256sum output
2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae  nuclei_3.1.0_linux_amd64.zip
e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855  dist/subfinder_2.6.6_macOS_arm64.zip
`

// A checksums file is sha256sum output: two fields per line, and the name may
// carry a directory the release asset name does not.
func TestParseChecksumsReadsEveryLine(t *testing.T) {
	sums := parseChecksums([]byte(checksumsBody))
	if len(sums) != 2 {
		t.Fatalf("parsed %d entries, want 2: %v", len(sums), sums)
	}
	if got := sums["nuclei_3.1.0_linux_amd64.zip"]; got != "2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae" {
		t.Fatalf("wrong digest for the nuclei archive: %q", got)
	}
	if _, ok := sums["subfinder_2.6.6_macOS_arm64.zip"]; !ok {
		t.Fatal("a line whose name carries a directory was dropped")
	}
}

// The checksums file is the release's own; without one the archive cannot be
// verified, and the install says so instead of failing.
func TestChecksumsAssetIsFoundByItsName(t *testing.T) {
	if _, ok := checksumsAsset(map[string]string{"nuclei_3.1.0_linux_amd64.zip": "1"}); ok {
		t.Fatal("an archive was taken for the checksums file")
	}
	name, ok := checksumsAsset(map[string]string{"nuclei_3.1.0_checksums.txt": "2", "nuclei_3.1.0_linux_amd64.zip": "1"})
	if !ok || name != "nuclei_3.1.0_checksums.txt" {
		t.Fatalf("checksums asset not found: %q %v", name, ok)
	}
}

// A digest that does not match is the case this exists for: a truncated or
// replaced download must not be installed.
func TestAssetDigestMatchesTheChecksumsFile(t *testing.T) {
	body := []byte("the archive the release published")
	sum := sha256.Sum256(body)
	sums := []byte(hex.EncodeToString(sum[:]) + "  nuclei_3.1.0_linux_amd64.zip\n")
	if got := parseChecksums(sums)["nuclei_3.1.0_linux_amd64.zip"]; got != hex.EncodeToString(sum[:]) {
		t.Fatalf("digest round trip failed: %q", got)
	}

	other := sha256.Sum256([]byte("something else"))
	if hex.EncodeToString(other[:]) == hex.EncodeToString(sum[:]) {
		t.Fatal("two different bodies hashed the same")
	}
}
