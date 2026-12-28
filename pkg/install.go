package pkg

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/google/go-github/github"
	"github.com/logrusorgru/aurora/v4"
	"github.com/projectdiscovery/gologger"
	ospath "github.com/projectdiscovery/pdtm/pkg/path"
	"github.com/projectdiscovery/pdtm/pkg/types"
	osutils "github.com/projectdiscovery/utils/os"
	"github.com/projectdiscovery/utils/syscallutil"
)

var (
	extIfFound = ".exe"
	au         = aurora.New(aurora.WithColors(true))
)

// Install installs given tool at path
func Install(path string, tool types.Tool) error {
	if err := types.ValidateTool(tool); err != nil {
		return err
	}
	if _, exists := ospath.GetExecutablePath(path, tool.Name); exists {
		return types.ErrIsInstalled
	}
	gologger.Info().Msgf("installing %s...", tool.Name)
	printRequirementInfo(tool)
	version, err := install(tool, path)
	if err != nil {
		return err
	}
	gologger.Info().Msgf("installed %s %s (%s)", tool.Name, version, au.BrightGreen("latest").String())
	return nil
}

// GoInstall installs given tool at path
func GoInstall(path string, tool types.Tool) error {
	if err := types.ValidateTool(tool); err != nil {
		return err
	}
	if _, exists := ospath.GetExecutablePath(path, tool.Name); exists {
		return types.ErrIsInstalled
	}
	gologger.Info().Msgf("installing %s with go install...", tool.Name)
	printRequirementInfo(tool)
	cmd := exec.Command("go", "install", "-v", fmt.Sprintf("github.com/projectdiscovery/%s/%s", tool.Repo, tool.GoInstallPath))
	cmd.Env = append(os.Environ(), "GOBIN="+path)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go install failed %s", string(output))
	}
	gologger.Info().Msgf("installed %s %s (%s)", tool.Name, tool.Version, au.BrightGreen("latest").String())
	return nil
}

func install(tool types.Tool, path string) (string, error) {
	builder := &strings.Builder{}
	builder.WriteString(tool.Name)
	builder.WriteString("_")
	builder.WriteString(strings.TrimPrefix(tool.Version, "v"))
	builder.WriteString("_")
	if strings.EqualFold(runtime.GOOS, "darwin") {
		builder.WriteString("macOS")
	} else {
		builder.WriteString(runtime.GOOS)
	}
	builder.WriteString("_")
	builder.WriteString(runtime.GOARCH)
	var id int
	var assetName string
	var isZip, isTar bool
loop:
	for asset, assetID := range tool.Assets {
		switch {
		case strings.Contains(asset, ".zip"):
			if strings.EqualFold(asset, builder.String()+".zip") {
				id, _ = strconv.Atoi(assetID)
				assetName = asset
				isZip = true
				break loop
			}
		case strings.Contains(asset, ".tar.gz"):
			if strings.EqualFold(asset, builder.String()+".tar.gz") {
				id, _ = strconv.Atoi(assetID)
				assetName = asset
				isTar = true
				break loop
			}
		}
	}
	builder.Reset()

	// handle if id is zero (no asset found)
	if id == 0 {
		return "", fmt.Errorf(types.ErrNoAssetFound, runtime.GOOS, runtime.GOARCH)
	}

	_, rdurl, err := GithubClient().Repositories.DownloadReleaseAsset(context.Background(), types.Organization, tool.Repo, int64(id))
	if err != nil {
		if arlErr, ok := err.(*github.AbuseRateLimitError); ok {
			// Provide user with more info regarding the rate limit
			gologger.Error().Msgf("error for remaining request per hour: %s, RetryAfter: %s", err.Error(), arlErr.RetryAfter)
		}
		return "", err
	}

	body, err := fetchAsset(tool.Name, rdurl)
	if err != nil {
		return "", err
	}

	// The archive is verified against the release's own checksums file before
	// anything is written to the path: a download that was truncated, proxied or
	// replaced on the way in is otherwise installed and run as the tool.
	if err := verifyReleaseAsset(tool, assetName, body); err != nil {
		return "", err
	}

	switch {
	case isZip:
		err := downloadZip(bytes.NewReader(body), tool.Name, path)
		if err != nil {
			return "", err
		}
	case isTar:
		err := downloadTar(bytes.NewReader(body), tool.Name, path)
		if err != nil {
			return "", err
		}
	}
	return tool.Version, nil
}

// assetClient fetches release assets. A download that stalls must not hang the
// install forever, which is what an unconfigured http.Get did.
var assetClient = &http.Client{Timeout: 10 * time.Minute}

// fetchAsset downloads a release asset into memory. The archive is read whole so
// it can be verified before it is extracted.
func fetchAsset(toolName, url string) ([]byte, error) {
	resp, err := assetClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			gologger.Warning().Msgf("Error closing response body: %s", err)
		}
	}()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("could not download %s asset: unexpected status %d", toolName, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

// checksumsAsset returns the name of the release's checksums file, if it has one.
func checksumsAsset(assets map[string]string) (string, bool) {
	for asset := range assets {
		if strings.HasSuffix(strings.ToLower(asset), "_checksums.txt") {
			return asset, true
		}
	}
	return "", false
}

// parseChecksums reads a `sha256sum` file: one "<hex>  <file name>" per line.
func parseChecksums(body []byte) map[string]string {
	sums := make(map[string]string)
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) != 2 {
			continue
		}
		// some publishers prefix the name with a directory
		sums[filepath.Base(fields[1])] = strings.ToLower(fields[0])
	}
	return sums
}

// verifyReleaseAsset checks the downloaded archive against the release's
// checksums file. A release that publishes no checksums file is installed
// unverified, with a warning: third-party tools in the list may not have one.
func verifyReleaseAsset(tool types.Tool, assetName string, body []byte) error {
	checksumsName, ok := checksumsAsset(tool.Assets)
	if !ok {
		gologger.Warning().Msgf("%s: the release publishes no checksums file, so %s is installed unverified", tool.Name, assetName)
		return nil
	}
	id, err := strconv.Atoi(tool.Assets[checksumsName])
	if err != nil || id == 0 {
		return fmt.Errorf("%s: could not read the checksums asset id for %s", tool.Name, checksumsName)
	}
	_, url, err := GithubClient().Repositories.DownloadReleaseAsset(context.Background(), types.Organization, tool.Repo, int64(id))
	if err != nil {
		return fmt.Errorf("%s: could not download %s: %w", tool.Name, checksumsName, err)
	}
	sumsBody, err := fetchAsset(tool.Name, url)
	if err != nil {
		return err
	}
	expected, ok := parseChecksums(sumsBody)[assetName]
	if !ok {
		return fmt.Errorf("%s: %s does not list %s", tool.Name, checksumsName, assetName)
	}
	got := sha256.Sum256(body)
	if !strings.EqualFold(hex.EncodeToString(got[:]), expected) {
		return fmt.Errorf("%s: %s does not match its checksum (expected %s, got %s); nothing was installed", tool.Name, assetName, expected, hex.EncodeToString(got[:]))
	}
	return nil
}

func downloadTar(reader io.Reader, toolName, path string) error {
	gzipReader, err := gzip.NewReader(reader)
	if err != nil {
		return err
	}
	tarReader := tar.NewReader(gzipReader)
	found := false
	// iterate through the files in the archive
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if !strings.EqualFold(strings.TrimSuffix(header.FileInfo().Name(), extIfFound), toolName) {
			continue
		}
		// if the file is not a directory, extract it
		if !header.FileInfo().IsDir() {
			filePath := filepath.Join(path, header.FileInfo().Name())
			if !strings.HasPrefix(filePath, filepath.Clean(path)+string(os.PathSeparator)) {
				return fmt.Errorf("invalid file path in archive: %s", header.FileInfo().Name())
			}

			if err := os.MkdirAll(filepath.Dir(filePath), os.ModePerm); err != nil {
				return err
			}

			dstFile, err := os.OpenFile(filePath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, header.FileInfo().Mode())
			if err != nil {
				return err
			}
			// copy the file data from the archive
			_, err = io.Copy(dstFile, tarReader)
			if err != nil {
				// close before removing: an open handle blocks deletion on Windows
				_ = dstFile.Close()
				_ = os.Remove(filePath)
				return err
			}
			if err := dstFile.Close(); err != nil {
				gologger.Warning().Msgf("Error closing file: %s", err)
			}
			// set the file permissions
			err = os.Chmod(dstFile.Name(), 0755)
			if err != nil {
				return err
			}
			found = true
		}
	}
	if !found {
		return fmt.Errorf("%s binary not found in release asset", toolName)
	}
	return nil
}

func downloadZip(reader io.Reader, toolName, path string) error {
	buff := bytes.NewBuffer([]byte{})
	size, err := io.Copy(buff, reader)
	if err != nil {
		return err
	}
	zipReader, err := zip.NewReader(bytes.NewReader(buff.Bytes()), size)
	if err != nil {
		return err
	}
	found := false
	for _, f := range zipReader.File {
		if !strings.EqualFold(strings.TrimSuffix(f.Name, extIfFound), toolName) {
			continue
		}
		filePath := filepath.Join(path, f.Name)
		if !strings.HasPrefix(filePath, filepath.Clean(path)+string(os.PathSeparator)) {
			return fmt.Errorf("invalid file path in archive: %s", f.Name)
		}

		if err := extractZipFile(f, filePath); err != nil {
			return err
		}
		found = true
	}
	if !found {
		return fmt.Errorf("%s binary not found in release asset", toolName)
	}
	return nil
}

// extractZipFile writes one archive entry to filePath. The entry is opened
// before the destination so a corrupt entry leaves no empty file behind.
func extractZipFile(f *zip.File, filePath string) error {
	if err := os.MkdirAll(filepath.Dir(filePath), os.ModePerm); err != nil {
		return err
	}
	fileInArchive, err := f.Open()
	if err != nil {
		return err
	}
	defer func() {
		if err := fileInArchive.Close(); err != nil {
			gologger.Warning().Msgf("Error closing file in archive: %s", err)
		}
	}()

	dstFile, err := os.OpenFile(filePath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
	if err != nil {
		return err
	}
	if _, err := io.Copy(dstFile, fileInArchive); err != nil {
		_ = dstFile.Close()
		_ = os.Remove(filePath)
		return err
	}
	if err := os.Chmod(dstFile.Name(), 0755); err != nil {
		_ = dstFile.Close()
		return err
	}
	if err := dstFile.Close(); err != nil {
		gologger.Warning().Msgf("Error closing file: %s", err)
	}
	return nil
}

func printRequirementInfo(tool types.Tool) {
	specs := getSpecs(tool)

	printTitle := true
	stringBuilder := &strings.Builder{}
	for _, spec := range specs {
		if requirementSatisfied(spec.Name) {
			continue
		}
		if printTitle {
			fmt.Fprintf(stringBuilder, "%s\n", au.Bold(tool.Name+" requirements:").String())
			printTitle = false
		}
		instruction := getFormattedInstruction(spec)
		isRequired := getRequirementStatus(spec)
		fmt.Fprintf(stringBuilder, "%s %s\n", isRequired, instruction)
	}
	if stringBuilder.Len() > 0 {
		gologger.Info().Msgf("%s", stringBuilder.String())
	}
}

func getRequirementStatus(spec types.ToolRequirementSpecification) string {
	if spec.Required {
		return au.Yellow("required").String()
	}
	return au.BrightGreen("optional").String()
}

func getFormattedInstruction(spec types.ToolRequirementSpecification) string {
	return strings.Replace(spec.Instruction, "$CMD", spec.Command, 1)
}

func getSpecs(tool types.Tool) []types.ToolRequirementSpecification {
	var specs []types.ToolRequirementSpecification
	for _, requirement := range tool.Requirements {
		if requirement.OS == runtime.GOOS {
			specs = append(specs, requirement.Specification...)
		}
	}
	return specs
}

func requirementSatisfied(requirementName string) bool {
	if strings.HasPrefix(requirementName, "lib") {
		libNames := appendLibExtensionForOS(requirementName)
		for _, libName := range libNames {
			_, sysErr := syscallutil.LoadLibrary(libName)
			if sysErr == nil {
				return true
			}
		}
		return false
	}
	_, execErr := exec.LookPath(requirementName)
	return execErr == nil
}

func appendLibExtensionForOS(lib string) []string {
	switch {
	case osutils.IsWindows():
		return []string{fmt.Sprintf("%s.dll", lib), lib}
	case osutils.IsLinux():
		return []string{fmt.Sprintf("%s.so", lib), lib}
	case osutils.IsOSX():
		return []string{fmt.Sprintf("%s.dylib", lib), lib}
	default:
		return []string{lib}
	}
}
