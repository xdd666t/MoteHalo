package filedialog

import (
	"os"
	"path/filepath"
	"strings"
)

// resolvePickedFolderCandidate 当用户点击“选定文件夹”时，优先取当前高亮选中的文件夹，否则回退当前浏览目录。
func resolvePickedFolderCandidate(selectedPath, currentFolder string, isDirFn func(string) bool) string {
	sel := strings.TrimSpace(selectedPath)
	if sel != "" && isDirFn != nil && isDirFn(sel) {
		return filepath.Clean(sel)
	}
	cur := strings.TrimSpace(currentFolder)
	if cur != "" {
		return filepath.Clean(cur)
	}
	return ""
}

func parseDefaultDialogPath(raw string, statFn func(string) (os.FileInfo, error)) (dir string, fileName string) {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return "", ""
	}
	if statFn != nil {
		if info, err := statFn(clean); err == nil {
			if info.IsDir() {
				return filepath.Clean(clean), ""
			}
			return filepath.Clean(filepath.Dir(clean)), filepath.Base(clean)
		}
	}
	return filepath.Clean(clean), ""
}
