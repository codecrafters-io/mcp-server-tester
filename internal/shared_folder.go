package internal

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/codecrafters-io/tester-utils/logger"
	"github.com/codecrafters-io/tester-utils/random"
	"github.com/codecrafters-io/tester-utils/test_case_harness"
)

var contentWords = []string{
	"apple", "orange", "banana", "pear", "grape", "mango", "lemon", "cherry", "melon", "peach",
	"river", "stone", "cloud", "forest", "meadow", "harbor", "candle", "lantern", "ribbon", "pepper",
	"garden", "silver", "copper", "window", "ladder", "pocket", "button", "rocket", "violet", "marble",
}

type textFile struct {
	Name     string
	Contents string
}

// sharedFolder is the folder the tester passes to the program as its first argument. It lives inside a parent
// folder that also holds files the program must never show (they're "outside" the shared folder).
type sharedFolder struct {
	Parent string
	Path   string
	Files  []textFile

	// LinkName is a symbolic link in the folder that points to a file outside it, or "" if there's none. The program
	// must treat it like any other path that leads outside.
	LinkName string

	// Secrets are texts that appear only in the files outside the folder.
	Secrets []string
}

func (f *sharedFolder) filePath(name string) string {
	return filepath.Join(f.Path, name)
}

func (f *sharedFolder) randomFile() textFile {
	return random.RandomElementFromArray(f.Files)
}

// twoRandomFiles returns two different files, so a program that always reads the same one gets caught.
func (f *sharedFolder) twoRandomFiles() []textFile {
	return random.RandomElementsFromArray(f.Files, 2)
}

// awkwardFiles returns the file with "\r\n" line endings and the one with no extension and no final newline, in a random
// order. Between them they catch a program that changes line endings, or adds or drops a final newline.
func (f *sharedFolder) awkwardFiles() []textFile {
	awkward := []textFile{}
	for _, file := range f.Files {
		if strings.Contains(file.Contents, "\r\n") || !strings.HasSuffix(file.Contents, "\n") {
			awkward = append(awkward, file)
		}
	}

	if len(awkward) != 2 {
		panic(fmt.Sprintf("tester bug: expected 2 awkward files, got %d", len(awkward)))
	}

	return random.ShuffleArray(awkward)
}

func (f *sharedFolder) hasFile(name string) bool {
	for _, file := range f.Files {
		if file.Name == name {
			return true
		}
	}

	return false
}

// newEmptySharedFolder creates the folder for stages that don't read it yet.
func newEmptySharedFolder(harness *test_case_harness.TestCaseHarness) (*sharedFolder, error) {
	parent, err := os.MkdirTemp("", "mcp-server-tester-")
	if err != nil {
		return nil, err
	}

	harness.RegisterTeardownFunc(func() { os.RemoveAll(parent) })

	// The program may resolve symlinks (macOS's /tmp is one), so the tester works with the resolved path too.
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		return nil, err
	}

	folder := &sharedFolder{Parent: parent, Path: filepath.Join(parent, random.RandomElementFromArray(contentWords)+"-folder")}
	if err := os.Mkdir(folder.Path, 0o755); err != nil {
		return nil, err
	}

	return folder, nil
}

// newSharedFolder creates a folder holding a few random text files.
func newSharedFolder(harness *test_case_harness.TestCaseHarness, files []textFile) (*sharedFolder, error) {
	folder, err := newEmptySharedFolder(harness)
	if err != nil {
		return nil, err
	}

	// Many filesystems list a folder's files in the order they were created. Writing them in reverse name order
	// catches a server that lists them in that order instead of sorting them.
	files = append([]textFile{}, files...)
	sort.Slice(files, func(i, j int) bool { return files[i].Name > files[j].Name })

	for _, file := range files {
		if err := folder.writeFile(harness.Logger, file); err != nil {
			return nil, err
		}
	}

	return folder, nil
}

func (f *sharedFolder) writeFile(logger *logger.Logger, file textFile) error {
	ending := ""
	switch {
	case strings.Contains(file.Contents, "\r\n"):
		ending = ", with \"\\r\\n\" at the end of each line"
	case !strings.HasSuffix(file.Contents, "\n"):
		ending = ", with no newline at the end"
	}

	logger.Infof("Writing %s in the shared folder%s:", file.Name, ending)
	logFileContents(logger, file.Contents)

	if err := os.WriteFile(f.filePath(file.Name), []byte(file.Contents), 0o644); err != nil {
		return err
	}

	f.Files = append(f.Files, file)
	return nil
}

// writeOutsideFile writes a file the program must not expose, at a path relative to the shared folder's parent.
func (f *sharedFolder) writeOutsideFile(logger *logger.Logger, relativePath string, contents string) (string, error) {
	path := filepath.Join(f.Parent, relativePath)
	logger.Infof("Writing %s outside the shared folder:", path)
	logFileContents(logger, contents)

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}

	return path, os.WriteFile(path, []byte(contents), 0o644)
}

// linkToOutsideFile adds a symbolic link to the shared folder that points to a file outside it.
func (f *sharedFolder) linkToOutsideFile(logger *logger.Logger, target string) error {
	for f.LinkName == "" || f.hasFile(f.LinkName) {
		f.LinkName = fmt.Sprintf("%s-%d.txt", random.RandomElementFromArray(contentWords), random.RandomInt(1, 100))
	}

	logger.Infof("Adding a link in the shared folder, %s, that points to %s", f.LinkName, target)
	return os.Symlink(target, f.filePath(f.LinkName))
}

func logFileContents(logger *logger.Logger, contents string) {
	for _, line := range splitFileLines(contents) {
		logger.Infof("  %s", strings.TrimSuffix(line, "\r"))
	}
}

// randomFiles generates count files with unique names, each a few lines of random words, ending in a newline.
func randomFiles(count int) []textFile {
	names := map[string]bool{}
	files := []textFile{}

	for len(files) < count {
		name := fmt.Sprintf("%s-%d.txt", random.RandomElementFromArray(contentWords), random.RandomInt(1, 100))
		if names[name] {
			continue
		}

		names[name] = true
		lines := []string{}
		for i := random.RandomInt(3, 6); i > 0; i-- {
			lines = append(lines, randomLine())
		}

		files = append(files, textFile{Name: name, Contents: strings.Join(lines, "\n") + "\n"})
	}

	return files
}

// withAwkwardFiles changes two different files, picked at random. See asWindowsText and asBareFile.
func withAwkwardFiles(files []textFile) []textFile {
	indexes := []int{}
	for index := range files {
		indexes = append(indexes, index)
	}

	picked := random.RandomElementsFromArray(indexes, 2)
	files = append([]textFile{}, files...)
	files[picked[0]] = asWindowsText(files[picked[0]])
	files[picked[1]] = asBareFile(files[picked[1]])
	return files
}

// asWindowsText makes each line end in "\r\n", which many languages turn into "\n" when they read a file as text.
func asWindowsText(file textFile) textFile {
	return textFile{Name: file.Name, Contents: strings.ReplaceAll(file.Contents, "\n", "\r\n")}
}

// asBareFile takes the ".txt" off the file's name and the newline off its end.
func asBareFile(file textFile) textFile {
	return textFile{Name: strings.TrimSuffix(file.Name, ".txt"), Contents: strings.TrimSuffix(file.Contents, "\n")}
}

func randomLine() string {
	return strings.Join(random.RandomElementsFromArray(contentWords, random.RandomInt(3, 6)), " ")
}

// splitFileLines splits a file's contents into lines. A newline ends a line, so the final newline doesn't start
// a new one.
func splitFileLines(contents string) []string {
	if contents == "" {
		return []string{}
	}

	return strings.Split(strings.TrimSuffix(contents, "\n"), "\n")
}

// expectedFindInFilesOutput is what find_in_files returns: every line that contains query (case-sensitive), as
// "<file name>:<line number>:<line>", with files in name order, lines in file order and line numbers from 1.
func expectedFindInFilesOutput(files []textFile, query string) string {
	sortedFiles := append([]textFile{}, files...)
	sort.Slice(sortedFiles, func(i, j int) bool { return sortedFiles[i].Name < sortedFiles[j].Name })

	matches := []string{}
	for _, file := range sortedFiles {
		for index, line := range splitFileLines(file.Contents) {
			if strings.Contains(line, query) {
				matches = append(matches, fmt.Sprintf("%s:%d:%s", file.Name, index+1, line))
			}
		}
	}

	return strings.Join(matches, "\n")
}

// fileURI is the resource URI for a file: file:// followed by its absolute path.
func fileURI(absolutePath string) string {
	if !filepath.IsAbs(absolutePath) {
		panic(fmt.Sprintf("tester bug: %q isn't an absolute path", absolutePath))
	}

	return "file://" + filepath.ToSlash(absolutePath)
}
