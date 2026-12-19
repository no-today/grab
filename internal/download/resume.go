// download 模块的断点记录。
// .part 旁的 .resume 文件记下格式键、总长与已完成分段；fetcher 据此跳过已落盘的分段。
package download

import (
	"encoding/json"
	"os"
	"sync"
)

const resumeSuffix = ".resume"

// resumeState 以格式键与总长识别同一条流：签名 URL 每次解析都会变，二者不变。
type resumeState struct {
	Key  string         `json:"key"`
	Size int64          `json:"size"`
	Done map[int64]bool `json:"done"` // 分段起点 → 已完成

	path string
	mu   sync.Mutex
}

// loadResume 读取 part 对应的断点。键或总长不符、记录损坏、part 缺失时返回空记录，调用方从头下载。
func loadResume(part, key string, size int64) *resumeState {
	fresh := &resumeState{Key: key, Size: size, Done: map[int64]bool{}, path: part + resumeSuffix}
	raw, err := os.ReadFile(fresh.path)
	if err != nil {
		return fresh
	}
	var old resumeState
	if json.Unmarshal(raw, &old) != nil || old.Key != key || old.Size != size || old.Done == nil {
		return fresh
	}
	if st, err := os.Stat(part); err != nil || st.Size() != size {
		return fresh
	}
	old.path = fresh.path
	return &old
}

// bytes 返回已完成分段的字节总数。
func (r *resumeState) bytes(chunk int64) int64 {
	var n int64
	for start := range r.Done {
		n += min(chunk, r.Size-start)
	}
	return n
}

// mark 记下一个完成的分段并立即落盘，进程被杀也只丢正在下载的分段。
func (r *resumeState) mark(start int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Done[start] = true
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tmp := r.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, r.path)
}

func (r *resumeState) remove() { os.Remove(r.path) }
