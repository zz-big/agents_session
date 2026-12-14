package service

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"asx/internal/model"
)

var ErrAttachmentNotStored = errors.New("attachment content was not captured")

func (d *Desktop) Attachment(ctx context.Context, machine string, q AttachmentKey) (AttachmentContent, error) {
	r, err := d.machines.Reader(machine)
	if err != nil {
		return AttachmentContent{}, err
	}
	v, err := r.GetAttachment(ctx, q.store())
	if err != nil {
		return AttachmentContent{}, err
	}
	if v.Data == nil {
		return AttachmentContent{}, fmt.Errorf("desktop: %w (%d bytes)", ErrAttachmentNotStored, v.Bytes)
	}
	return AttachmentContent{FileName: attachmentFileName(v), MediaType: v.MediaType, Data: v.Data}, nil
}

var ErrInsideAgentData = errors.New("refusing to write inside agent data")

var (
	ErrAttachmentWithoutPath = errors.New("attachment has no local path")
	ErrAttachmentNotOpenable = errors.New("attachment is not a document or image that opens directly")
)

var openableExtensions = map[string]bool{
	".pdf": true, ".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true,
	".txt": true, ".md": true, ".csv": true, ".json": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
}

func openable(path *string) bool {
	return path != nil && openableExtensions[strings.ToLower(filepath.Ext(*path))]
}

func (d *Desktop) attachmentPath(ctx context.Context, q AttachmentKey) (string, error) {
	r, err := d.machines.Reader("")
	if err != nil {
		return "", err
	}
	v, err := r.GetAttachment(ctx, q.store())
	if err != nil {
		return "", err
	}
	if v.Path == nil || !filepath.IsAbs(*v.Path) {
		return "", fmt.Errorf("desktop: %w", ErrAttachmentWithoutPath)
	}
	if _, err := os.Lstat(*v.Path); err != nil {
		return "", fmt.Errorf("desktop: attachment file: %w", err)
	}
	return *v.Path, nil
}

func RevealAttachment(ctx context.Context, d *Desktop, q AttachmentKey, reveal func(path string) error) error {
	path, err := d.attachmentPath(ctx, q)
	if err != nil {
		return err
	}
	return reveal(path)
}

func OpenAttachment(ctx context.Context, d *Desktop, q AttachmentKey, open func(path string) error) error {
	path, err := d.attachmentPath(ctx, q)
	if err != nil {
		return err
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("desktop: attachment file: %w", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		return fmt.Errorf("desktop: attachment file: %w", err)
	}
	if !info.Mode().IsRegular() || !openable(&target) {
		return fmt.Errorf("desktop: %w: %s", ErrAttachmentNotOpenable, filepath.Base(path))
	}
	return open(target)
}

func SaveAttachment(ctx context.Context, d *Desktop, machine string, q AttachmentKey, choose func(fileName string) (string, error)) (bool, error) {
	content, err := d.Attachment(ctx, machine, q)
	if err != nil {
		return false, err
	}
	path, err := choose(content.FileName)
	if err != nil || path == "" {
		return false, err
	}
	if !filepath.IsAbs(path) {
		return false, fmt.Errorf("desktop: save attachment: path is not absolute: %s", path)
	}
	roots, err := d.agentRoots(ctx)
	if err != nil {
		return false, err
	}
	target := resolveExisting(path)
	for _, root := range roots {
		if within(resolveExisting(root), target) || within(filepath.Clean(root), filepath.Clean(path)) {
			return false, fmt.Errorf("desktop: save attachment: %w: %s", ErrInsideAgentData, root)
		}
	}
	if err = os.WriteFile(target, content.Data, 0o644); err != nil {
		return false, err
	}
	return true, nil
}

func resolveExisting(path string) string {
	path = filepath.Clean(path)
	var rest []string
	for dir := path; ; dir = filepath.Dir(dir) {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(append([]string{resolved}, rest...)...)
		}
		if filepath.Dir(dir) == dir {
			return path
		}
		rest = append([]string{filepath.Base(dir)}, rest...)
	}
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

var preferredExtensions = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp",
	"application/pdf": ".pdf", "text/plain": ".txt", "text/markdown": ".md", "application/json": ".json",
}

func attachmentFileName(v model.Attachment) string {
	if v.Name != nil {
		if base := filepath.Base(*v.Name); base != "." && base != string(filepath.Separator) && base != "" {
			return base
		}
	}
	ext := preferredExtensions[v.MediaType]
	if ext == "" {
		if all, err := mime.ExtensionsByType(v.MediaType); err == nil && len(all) > 0 {
			ext = all[0]
		}
	}
	return fmt.Sprintf("%s-%d-%d-%d%s", v.Kind, v.TurnSeq+1, v.ItemSeq, v.Index+1, ext)
}
