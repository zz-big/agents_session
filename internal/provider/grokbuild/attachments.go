package grokbuild

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"

	"asx/internal/model"
	"asx/internal/provider/assemble"
	"asx/internal/provider/filesource"
)

var (
	imageFilesTag = regexp.MustCompile(`(?s)<image_files>(.*?)</image_files>`)
	imageFileLine = regexp.MustCompile(`(?m)^\d+\.\s+(\S.*?)\s*$`)
)

func imagePaths(blocks []block) []string {
	var paths []string
	for _, blk := range blocks {
		if blk.Type != "text" {
			continue
		}
		for _, m := range imageFilesTag.FindAllStringSubmatch(blk.Text, -1) {
			for _, line := range imageFileLine.FindAllStringSubmatch(m[1], -1) {
				paths = append(paths, line[1])
			}
		}
	}
	return paths
}

func (c *checkpoint) images(p *Provider, blocks []block, turn, item int, b *model.Batch) {
	attach := assemble.Attacher{Session: c.Session.Key, TurnSeq: turn, ItemSeq: item, Batch: b}
	for position, path := range imagePaths(blocks) {
		v, err := p.projectAsset(path)
		attach.Add(fmt.Sprintf("attachment:%d:%d:%d", turn, item, position), v, err)
	}
}

func (p *Provider) projectAsset(path string) (model.Attachment, error) {
	name := filepath.Base(path)
	for _, root := range []struct{ marker, dir string }{
		{"/.grok/agent-host-daemon/projects/", p.projects},
		{"/.cursor/projects/", p.oldProjects},
	} {
		_, rel, ok := strings.Cut(filepath.ToSlash(path), root.marker)
		if !ok {
			continue
		}
		parts := strings.Split(rel, "/")
		if len(parts) != 3 || parts[0] == "" || parts[1] != "assets" || !filepath.IsLocal(rel) {
			break
		}
		a, err := filesource.ReadAttachment(filepath.Join(root.dir, filepath.FromSlash(rel)), model.AttachmentImage, assemble.MediaType(name), "")
		if errors.Is(err, fs.ErrNotExist) {
			return model.Attachment{}, fmt.Errorf("image %s is missing", name)
		}
		if err != nil {
			return model.Attachment{}, err
		}
		a.Name = &name
		return a, nil
	}
	return assemble.Reference(name, path, "", 0)
}
