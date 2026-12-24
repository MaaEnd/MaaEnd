package main

import (
	"archive/zip"
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reservelog"
)

var partName = regexp.MustCompile(`(?i)^(.+)-part([0-9]+)\.zip$`)

// MXU exports independent ZIPs. Validate the parts we can see; only the
// event stream itself can prove that the selected run has an ending.
func orderedPaths(paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, errors.New("supply go-service.log or the ZIP files of one export")
	}
	ordered := make([]string, len(paths))
	var prefix string
	for _, name := range paths {
		match := partName.FindStringSubmatch(filepath.Base(name))
		if match == nil {
			if len(paths) == 1 {
				return paths, nil
			}
			return nil, errors.New("multiple inputs must be -partNN.zip files from one export")
		}
		if prefix != "" && !strings.EqualFold(prefix, match[1]) {
			return nil, errors.New("parts belong to different ZIP exports")
		}
		prefix = match[1]
		part, err := strconv.Atoi(match[2])
		if err != nil || part < 1 {
			return nil, fmt.Errorf("invalid part number in %s", name)
		}
		if part > len(ordered) {
			return nil, fmt.Errorf("missing ZIP parts: received %d files including part%02d", len(paths), part)
		}
		if ordered[part-1] != "" {
			return nil, fmt.Errorf("duplicate ZIP part%02d", part)
		}
		ordered[part-1] = name
	}
	return ordered, nil
}

type visitor func(reservelog.Record, error) error

func readLogs(paths []string, visit visitor) error {
	found := false
	for _, name := range paths {
		if !strings.EqualFold(filepath.Ext(name), ".zip") {
			file, err := os.Open(name)
			if err != nil {
				return err
			}
			defer file.Close()
			return readLines(file, name, visit)
		}
		ok, err := readZip(name, visit)
		if err != nil {
			return err
		}
		found = found || ok
	}
	if !found {
		return errors.New("no go-service.log in the supplied ZIP files")
	}
	return nil
}

func readZip(name string, visit visitor) (bool, error) {
	archive, err := zip.OpenReader(name)
	if err != nil {
		return false, fmt.Errorf("%s: %w", name, err)
	}
	defer archive.Close()
	found := false
	for _, entry := range archive.File {
		if entry.FileInfo().IsDir() || !strings.EqualFold(path.Base(strings.ReplaceAll(entry.Name, `\`, "/")), "go-service.log") {
			continue
		}
		found = true
		reader, err := entry.Open()
		if err != nil {
			return false, fmt.Errorf("%s/%s: %w", name, entry.Name, err)
		}
		err = readLines(reader, name+"/"+entry.Name, visit)
		reader.Close()
		if err != nil {
			return false, err
		}
	}
	return found, nil
}

func readLines(src io.Reader, name string, visit visitor) error {
	scanner := bufio.NewScanner(src)
	// Other components can write HTML in a single line, beyond Scanner's
	// default 64 KiB. Never buffer a whole log or silently ignore read errors.
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	line := 0
	for scanner.Scan() {
		line++
		r, matched, err := reservelog.Decode(scanner.Bytes())
		if !matched {
			continue
		}
		if err != nil {
			err = fmt.Errorf("%s:%d: %w", name, line, err)
		}
		if err := visit(r, err); err != nil {
			return fmt.Errorf("%s:%d: %w", name, line, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("%s:%d: %w", name, line+1, err)
	}
	return nil
}
