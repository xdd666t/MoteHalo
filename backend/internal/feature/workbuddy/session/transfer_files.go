package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

func syncWBExtensionHistory(extDataDir, sourceUID, targetUID, backupRoot string) (added, replaced, scanned int, err error) {
	srcOuter := filepath.Join(extDataDir, sourceUID)
	if err = rejectSymlink(srcOuter); err != nil {
		return 0, 0, 0, err
	}
	ides, rErr := os.ReadDir(srcOuter)
	if rErr != nil {
		return 0, 0, 0, nil
	}
	for _, ide := range ides {
		if !ide.IsDir() {
			continue
		}
		srcHist := filepath.Join(srcOuter, ide.Name(), sourceUID, "history")
		wsEntries, wErr := os.ReadDir(srcHist)
		if wErr != nil {
			continue
		}
		dstHist := filepath.Join(extDataDir, targetUID, ide.Name(), targetUID, "history")
		for _, ws := range wsEntries {
			if !ws.IsDir() {
				continue
			}
			a, r, mErr := mergeWorkspaceIndexAndDirs(
				filepath.Join(srcHist, ws.Name()),
				filepath.Join(dstHist, ws.Name()),
				filepath.Join(backupRoot, ide.Name(), ws.Name()),
			)
			if mErr != nil {
				return added, replaced, scanned, mErr
			}
			scanned++
			added += a
			replaced += r
		}
	}
	return added, replaced, scanned, nil
}

func mergeWorkspaceIndexAndDirs(srcWS, dstWS, backupDir string) (added, replaced int, err error) {
	srcConvs := readWBWorkspaceConvs(filepath.Join(srcWS, "index.json"))
	if len(srcConvs) == 0 {
		return 0, 0, nil
	}
	if _, stErr := os.Stat(dstWS); errors.Is(stErr, os.ErrNotExist) {
		if err = copyDirNoSymlinks(srcWS, dstWS); err != nil {
			return 0, 0, err
		}
		return len(srcConvs), 0, nil
	}
	dstIdxPath := filepath.Join(dstWS, "index.json")
	dstIdx, byID, merged := loadWBDestIndex(dstIdxPath, backupDir)
	for _, m := range srcConvs {
		a, r, mErr := mergeWBSingleConv(m, srcWS, dstWS, byID, &merged)
		if mErr != nil {
			return added, replaced, mErr
		}
		added += a
		replaced += r
	}
	if added == 0 && replaced == 0 {
		return 0, 0, nil
	}
	sort.Slice(merged, func(i, j int) bool { return convTimestamp(merged[i]) > convTimestamp(merged[j]) })
	dstIdx["conversations"] = merged
	enc, err := json.MarshalIndent(dstIdx, "", "  ")
	if err != nil {
		return added, replaced, err
	}
	return added, replaced, persistence.AtomicWriteFile(dstIdxPath, append(enc, '\n'), 0o600)
}

func readWBWorkspaceConvs(indexPath string) []map[string]any {
	raw, err := os.ReadFile(indexPath)
	if err != nil {
		return nil
	}
	var idx map[string]any
	if json.Unmarshal(raw, &idx) != nil || idx == nil {
		return nil
	}
	arr, _ := idx["conversations"].([]any)
	var out []map[string]any
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func loadWBDestIndex(dstIdxPath, backupDir string) (map[string]any, map[string]map[string]any, []map[string]any) {
	dstIdx := map[string]any{}
	if raw, rErr := os.ReadFile(dstIdxPath); rErr == nil {
		_ = json.Unmarshal(raw, &dstIdx)
		_ = copyFileBackup(dstIdxPath, filepath.Join(backupDir, "index.json"))
	}
	dstConvs, _ := dstIdx["conversations"].([]any)
	byID := make(map[string]map[string]any, len(dstConvs))
	var merged []map[string]any
	for _, it := range dstConvs {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if id, _ := m["id"].(string); id != "" {
			byID[id] = m
			merged = append(merged, m)
		}
	}
	return dstIdx, byID, merged
}

func mergeWBSingleConv(m map[string]any, srcWS, dstWS string, byID map[string]map[string]any, merged *[]map[string]any) (int, int, error) {
	id, _ := m["id"].(string)
	if id == "" || strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return 0, 0, nil
	}
	srcConvDir := filepath.Join(srcWS, id)
	if st, sErr := os.Stat(srcConvDir); sErr != nil || !st.IsDir() {
		return 0, 0, nil
	}
	dstConvDir := filepath.Join(dstWS, id)
	prev, exists := byID[id]
	if !exists {
		if err := copyDirNoSymlinks(srcConvDir, dstConvDir); err != nil {
			return 0, 0, err
		}
		byID[id] = m
		*merged = append(*merged, m)
		return 1, 0, nil
	}
	if convTimestamp(m) <= convTimestamp(prev) {
		return 0, 0, nil
	}
	_ = os.RemoveAll(dstConvDir)
	if err := copyDirNoSymlinks(srcConvDir, dstConvDir); err != nil {
		return 0, 0, err
	}
	for i := range *merged {
		if (*merged)[i]["id"] == id {
			(*merged)[i] = m
			break
		}
	}
	return 0, 1, nil
}

func convTimestamp(m map[string]any) int64 {
	switch x := m["lastMessageAt"].(type) {
	case float64:
		return int64(x)
	case string:
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(x)); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

func transferLocalPins(configDir, srcUID, srcEnt, dstUID, dstEnt, backupDir string) (int, error) {
	pinPaths := func(uid, ent string) []string {
		if strings.TrimSpace(ent) == "" {
			ent = "personal"
		}
		st := filepath.Join(configDir, "storage")
		acc := filepath.Join(st, fmt.Sprintf("user-%s-%s", uid, ent))
		return []string{
			filepath.Join(acc, "global", "conversations.json"),
			filepath.Join(acc, "conversations.json"),
			filepath.Join(st, fmt.Sprintf("user-%s", uid), "conversations.json"),
		}
	}
	var srcPins []map[string]any
	for _, p := range pinPaths(srcUID, srcEnt) {
		_, items := readPinFile(p)
		srcPins = append(srcPins, items...)
	}
	if len(srcPins) == 0 {
		return 0, nil
	}
	dstPaths := pinPaths(dstUID, dstEnt)
	dstDoc, dstPins := readPinFile(dstPaths[0])
	seen := make(map[string]bool, len(dstPins))
	for _, it := range dstPins {
		if id, _ := it["id"].(string); id != "" {
			seen[id] = true
		}
	}
	added := 0
	for _, it := range srcPins {
		if id, _ := it["id"].(string); id != "" && !seen[id] {
			seen[id] = true
			dstPins = append(dstPins, it)
			added++
		}
	}
	if added == 0 {
		return 0, nil
	}
	if hostenv.FileExistsRegular(dstPaths[0]) {
		_ = copyFileBackup(dstPaths[0], filepath.Join(backupDir, "conversations.json"))
	}
	dstDoc["pinned"] = dstPins
	enc, err := json.MarshalIndent(dstDoc, "", "  ")
	if err != nil {
		return 0, err
	}
	return added, persistence.AtomicWriteFile(dstPaths[0], append(enc, '\n'), 0o600)
}

func readPinFile(path string) (map[string]any, []map[string]any) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return map[string]any{}, nil
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return map[string]any{}, nil
	}
	arr, _ := doc["pinned"].([]any)
	var items []map[string]any
	for _, el := range arr {
		if m, ok := el.(map[string]any); ok {
			items = append(items, m)
		}
	}
	return doc, items
}

func copyFileBackup(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func copyDirNoSymlinks(src, dst string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return errors.New(i18n.T("workbuddy.rejectSymlinkCopy", src))
	}
	if !fi.IsDir() {
		return copyFileBackup(src, dst)
	}
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := copyDirNoSymlinks(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
