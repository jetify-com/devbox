// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package configfile

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.jetify.com/devbox/internal/boxcli/usererr"
)

const toolVersionsFileName = ".tool-versions"

var toolVersionsAliases = map[string][]string{
	"go":      {"golang"},
	"nodejs":  {"node"},
	"python3": {"python"},
}

const maxVersionFileSize = 4096

var versionPattern = regexp.MustCompile(
	`^\d+(?:\.\d+)*` +
		`(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?` + // optional pre-release
		`(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`, // optional build metadata
)

func (c *ConfigFile) ResolveVersionFiles() error {
	if c.AbsRootPath == "" {
		return nil
	}
	dir := filepath.Dir(c.AbsRootPath)
	for i := range c.PackagesMutator.collection {
		pkg := &c.PackagesMutator.collection[i]
		if !isVersionFileRef(pkg.Version) {
			continue
		}
		version, err := readVersionFile(dir, pkg.Version, pkg.Name)
		if err != nil {
			// Use %v, not wrapping: a missing version file must not look like a
			// missing config file (os.ErrNotExist) to the config search.
			return usererr.New("package %q: cannot read its version from %q: %v",
				pkg.Name, pkg.Version, err)
		}
		pkg.Version = version
	}
	return nil
}

func isVersionFileRef(version string) bool {
	return strings.HasPrefix(version, ".") || strings.ContainsRune(version, '/') ||
		strings.ContainsRune(version, filepath.Separator)
}

func readVersionFile(dir, path, pkgName string) (string, error) {
	path, err := expandVersionFilePath(dir, path)
	if err != nil {
		return "", err
	}
	data, err := readSmallRegularFile(path)
	if err != nil {
		return "", err
	}
	var line string
	if filepath.Base(path) == toolVersionsFileName {
		line, err = toolVersion(data, pkgName)
		if err != nil {
			return "", fmt.Errorf("%s: %w", path, err)
		}
	} else {
		line = firstContentLine(data)
	}
	version := strings.TrimPrefix(line, "v")
	if !versionPattern.MatchString(version) {
		return "", fmt.Errorf("%s does not contain a version, found %q", path, line)
	}
	return version, nil
}

func expandVersionFilePath(dir, path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, path[1:]), nil
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}
	return filepath.Join(dir, path), nil
}

func readSmallRegularFile(path string) ([]byte, error) {
	// Stat before opening: opening a named pipe blocks until a writer appears.
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxVersionFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxVersionFileSize {
		return nil, fmt.Errorf("%s is larger than %d bytes", path, maxVersionFileSize)
	}
	return data, nil
}

func firstContentLine(data []byte) string {
	for _, line := range contentLines(data) {
		if !strings.HasPrefix(line, "#") {
			return line
		}
	}
	return ""
}

func contentLines(data []byte) []string {
	// Split on \n and \r so LF, CRLF and CR line endings all work, and drop
	// the UTF-8 byte order mark that some Windows editors write.
	text := strings.TrimPrefix(string(data), "\ufeff")
	var lines []string
	for _, line := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }) {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func toolVersion(data []byte, pkgName string) (string, error) {
	names := append([]string{pkgName}, toolVersionsAliases[pkgName]...)
	for _, line := range contentLines(data) {
		line, _, _ = strings.Cut(line, "#")
		fields := strings.Fields(line)
		// The first version is used; asdf treats the rest as fallbacks.
		if len(fields) >= 2 && slices.Contains(names, fields[0]) {
			return fields[1], nil
		}
	}
	return "", fmt.Errorf("no version listed for %s", strings.Join(names, " or "))
}
