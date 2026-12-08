package toolbox

// 视频去字幕任务：exec VSR（异步分钟级）+ 内存注册表。
// 命令形态来源实测（v2.4 设计稿 §5.2/坑 7.2/7.15）：
//   cwd 必须在 VSR 仓库根；-o 必须绝对路径；-c 顺序 ymin ymax xmin xmax；
//   日志 `Error during video processing` = 内部异常被吞、exit 0 也算失败（坑 7.5）；
//   `STTN Smart Erase (MPS|CPU)` 透出加速设备；无音轨的 CalledProcessError traceback 属正常。
// v1 取舍：任务注册表在内存（服务重启丢任务 → 查询 404），磁盘残留由 sweeper 回收。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 任务状态机：queued → processing → done | error | canceled（重启丢注册表 → 404）。
const (
	StatusQueued     = "queued"
	StatusProcessing = "processing"
	StatusDone       = "done"
	StatusError      = "error"
	StatusCanceled   = "canceled"
)

// jobID 形如 wmv_<hex>；API 层用它做路径穿越防护。
var jobIDRe = regexp.MustCompile(`^wmv_[0-9a-z]+$`)

// Job 一次视频去字幕任务。
type Job struct {
	ID                string    `json:"job_id"`
	Status            string    `json:"status"`
	Phase             string    `json:"phase"`
	SrcName           string    `json:"src_name"` // 原始文件名（下载命名用，永不进 argv）
	Device            string    `json:"device"`   // MPS / CPU（日志嗅探）
	Error             string    `json:"error,omitempty"`
	ProcessingSeconds int       `json:"processing_seconds"`
	StartedAt         time.Time `json:"started_at"`
	FinishedAt        time.Time `json:"finished_at"`
	LogTail           []string  `json:"log_tail"` // 关键日志尾（环式，最多 50 行）

	lock     sync.Mutex // 保护状态字段与日志环（run goroutine / Cancel / 快照三处并发）
	cmd      *exec.Cmd
	cancel   context.CancelFunc
	workdir  string
	outPath  string
	terminal bool // done/error/canceled
}

// RunningError 单飞行冲突（API 层映射 409 + running_job_id）。
type RunningError struct{ ID string }

func (e *RunningError) Error() string { return "已有任务在运行: " + e.ID }

// ErrNotFound 任务不存在（含服务重启丢注册表的场景）。
var ErrNotFound = errors.New("任务不存在（服务可能已重启）")

// Registry 视频任务注册表（单飞行：同一时刻最多一个 running 任务，防内存挤爆）。
type Registry struct {
	mu    sync.Mutex
	tb    *ToolBox
	jobs  map[string]*Job
	order []string // 插入顺序（任务列表排序用）
}

func (r *Registry) newJobID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "wmv_" + hex.EncodeToString(b)
}

// HasRunning 是否存在未终态任务。
func (r *Registry) HasRunning() (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range r.order {
		if j := r.jobs[id]; j != nil && !j.isTerminal() {
			return id, true
		}
	}
	return "", false
}

// isTerminal 终态判定（锁内读）。
func (j *Job) isTerminal() bool {
	j.lock.Lock()
	defer j.lock.Unlock()
	return j.terminal
}

// Get 按 ID 取任务快照（不存在 → ErrNotFound）。
func (r *Registry) Get(id string) (*Job, error) {
	if !jobIDRe.MatchString(id) {
		return nil, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok := r.jobs[id]
	if !ok {
		return nil, ErrNotFound
	}
	return j, nil
}

// IsRunning sweeper 用：目录对应任务是否仍在运行。
func (r *Registry) IsRunning(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok := r.jobs[id]
	return ok && j != nil && !j.terminal
}

// List 任务列表：running 在前，终态按完成时间倒序最多 20 条。
func (r *Registry) List() []*Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	var running, finished []*Job
	for i := len(r.order) - 1; i >= 0; i-- {
		j := r.jobs[r.order[i]]
		if j == nil {
			continue
		}
		if j.isTerminal() {
			finished = append(finished, j)
		} else {
			running = append(running, j)
		}
	}
	if len(finished) > 20 {
		finished = finished[:20]
	}
	return append(running, finished...)
}

// Create 落盘上传文件并启动 VSR 子进程（单飞行冲突 → *RunningError）。
// 坑 7.16：任务 ctx 必须独立于 HTTP 请求——gin 在 handler 返回后取消请求 ctx，
// 派生的 exec ctx 会连带取消，刚启动的子进程秒死（「启动失败: context canceled」）。
// 故这里不从 parent 派生，生命周期 = VideoTimeout，取消只走显式 Cancel。
func (r *Registry) Create(srcPath, srcName, ext string, region Rect) (*Job, error) {
	r.mu.Lock()
	var runID string // 注意：r.mu 已持有，不能调 HasRunning()（互斥锁不可重入）
	for _, jid := range r.order {
		if j := r.jobs[jid]; j != nil && !j.isTerminal() {
			runID = jid
			break
		}
	}
	if runID != "" {
		r.mu.Unlock()
		return nil, &RunningError{ID: runID}
	}
	id := r.newJobID()
	r.mu.Unlock()

	dir := filepath.Join(r.tb.Workdir, id)
	inDir := filepath.Join(dir, "in")
	outDir := filepath.Join(dir, "out")
	if err := os.MkdirAll(inDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	inPath := filepath.Join(inDir, "input"+ext)
	if err := os.Rename(srcPath, inPath); err != nil { // 上传临时文件与工作目录同盘，直接改名零拷贝
		return nil, err
	}
	outPath := filepath.Join(outDir, "output.mp4")

	ctx, cancel := context.WithTimeout(context.Background(), r.tb.VideoTimeout)
	// -c 顺序 ymin ymax xmin xmax（坑 7.3）；区域 clamp 由 API 层校验过
	cmd := exec.CommandContext(ctx, r.tb.VSRPython, "-u", "backend/main.py",
		"-i", inPath, "-o", outPath,
		"--inpaint-mode", "sttn-auto",
		"-c", strconv.Itoa(region.Y), strconv.Itoa(region.Y+region.H),
		strconv.Itoa(region.X), strconv.Itoa(region.X+region.W))
	cmd.Dir = r.tb.VSRRepo // 必须在仓库根：config 相对路径（坑 7.2）
	cmd.SysProcAttr = procGroupAttr()

	job := &Job{
		ID: id, Status: StatusQueued, Phase: "排队中",
		SrcName: srcName, StartedAt: time.Now(),
		workdir: dir, outPath: outPath, cmd: cmd, cancel: cancel,
	}
	r.mu.Lock()
	r.jobs[id] = job
	r.order = append(r.order, id)
	r.mu.Unlock()

	go r.run(job, ctx)
	return job, nil
}

// run 子进程编排：起进程 → 逐行喂日志 → 等退出 → 终态判定。
func (r *Registry) run(job *Job, ctx context.Context) {
	job.muGuard(func() {
		job.Status = StatusProcessing
		job.Phase = "模型加载 / 逐帧修复"
	})
	stdout, err := job.cmd.StdoutPipe()
	if err != nil {
		r.fail(job, "stdout 管道: "+err.Error())
		return
	}
	stderr, err := job.cmd.StderrPipe()
	if err != nil {
		r.fail(job, "stderr 管道: "+err.Error())
		return
	}
	// 超时击杀打进程组（坑 7.4），WaitDelay 兜底孤儿握管道
	cmd := job.cmd
	cmd.Cancel = func() error {
		killProcessGroup(cmd)
		return os.ErrProcessDone
	}
	cmd.WaitDelay = 5 * time.Second
	sawErrorLine := ""
	savedToDisk := false
	var lineMu sync.Mutex
	feed := func(line string) {
		lineMu.Lock()
		defer lineMu.Unlock()
		r.absorbLine(job, line, &sawErrorLine, &savedToDisk)
	}
	if err := job.cmd.Start(); err != nil {
		r.fail(job, "启动失败: "+err.Error())
		return
	}
	// 双管道都要读：VSR 的关键日志 stdout（print）与 stderr（tqdm/traceback）都有
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); r.feedLines(stdout, feed) }()
	go func() { defer wg.Done(); r.feedLines(stderr, feed) }()
	wg.Wait()
	waitErr := job.cmd.Wait()

	if ctx.Err() == context.DeadlineExceeded {
		r.fail(job, fmt.Sprintf("任务超时（限 %s），已终止进程组", r.tb.VideoTimeout))
		return
	}
	if job.Status == StatusCanceled { // Cancel 已定态
		return
	}
	if waitErr != nil {
		r.fail(job, "VSR 退出异常: "+waitErr.Error())
		return
	}
	// 坑 7.5 修订（真实素材验收实测）：VSR 出片完成后会在收尾阶段抛
	// `Error during video processing`（如音频合成 NoneType）——成品已完整。
	// 失败判定锚定「成品是否落盘」：无 Output saved 行 + 有 Error → 真失败（删半成品）；
	// 有 Output saved 行 → 成品完整，收尾异常降级为警告照常 done。
	if sawErrorLine != "" && !savedToDisk {
		r.fail(job, sawErrorLine)
		_ = os.Remove(job.outPath)
		return
	}
	if !fileExists(job.outPath) {
		r.fail(job, "VSR 正常退出但未产出成品文件")
		return
	}
	job.muGuard(func() {
		job.Status = StatusDone
		job.Phase = "完成"
		job.terminal = true
		job.FinishedAt = time.Now()
		if sawErrorLine != "" {
			job.appendLog("[Warning] 出片后 VSR 收尾异常（成品已完整，忽略）: " + sawErrorLine)
		}
		job.appendLog("[Complete] 成品已生成")
	})
}

// absorbLine 解析一行日志：三种正则（耗时 / 设备 / 内部异常）+ 关键行进环。
// 由 run goroutine 同步调用，字段写统一入锁。
func (r *Registry) absorbLine(job *Job, line string, sawError *string, savedToDisk *bool) {
	line = strings.TrimSpace(strings.Trim(line, "\r"))
	if line == "" {
		return
	}
	job.lock.Lock()
	defer job.lock.Unlock()
	if m := reProcessingTime.FindStringSubmatch(line); m != nil {
		job.ProcessingSeconds, _ = strconv.Atoi(m[1])
	}
	if m := reDevice.FindStringSubmatch(line); m != nil {
		job.Device = m[1]
	}
	// `Output saved to:` = 成品已落盘（坑 7.5 修订的失败判定锚点）
	if strings.Contains(line, "Output saved to:") {
		*savedToDisk = true
	}
	// 只有 `Error during video processing` 才是内部异常被吞的真失败（坑 7.5）；
	// 裸 Traceback 可能是无音轨视频的音轨合并 CalledProcessError（坑 7.12，出片正常）→ 只进日志
	if strings.Contains(line, "Error during video processing") {
		*sawError = line
	}
	for _, kw := range []string{"Subtitle removal model", "Subtitle Area", "Processing: ", "Complete", "Error", "Warning"} {
		if strings.Contains(line, kw) {
			job.appendLog(line)
			break
		}
	}
}

// feedLines 从管道逐行喂给 fn——VSR 的 tqdm 用 \r 刷新不换行，自定 SplitFunc 按 \r 与 \n 都切。
func (r *Registry) feedLines(rc io.Reader, fn func(string)) {
	buf := make([]byte, 0, 64*1024)
	tmp := make([]byte, 4096)
	for {
		n, err := rc.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			for {
				idx := strings.IndexAny(string(buf), "\r\n")
				if idx < 0 {
					break
				}
				fn(string(buf[:idx]))
				buf = buf[idx+1:]
			}
			if len(buf) > 256*1024 { // 无分隔的超长行防炸内存
				fn(string(buf))
				buf = buf[:0]
			}
		}
		if err != nil {
			if len(buf) > 0 {
				fn(string(buf))
			}
			return
		}
	}
}

var (
	reProcessingTime = regexp.MustCompile(`Processing time: (\d+) seconds`)
	reDevice         = regexp.MustCompile(`STTN Smart Erase \((MPS|CPU)\)`)
)

const logTailCap = 50

func (j *Job) appendLog(line string) {
	j.LogTail = append(j.LogTail, line)
	if len(j.LogTail) > logTailCap {
		j.LogTail = j.LogTail[len(j.LogTail)-logTailCap:]
	}
}

// muGuard 简化互斥写（Job 字段只在 run goroutine / Cancel / 快照三处碰，锁在 Registry 层面
// 不够细，用 Job 内嵌互斥锁保护状态与日志）。
func (j *Job) muGuard(fn func()) {
	j.lock.Lock()
	defer j.lock.Unlock()
	fn()
}

// Cancel 取消任务：杀进程组 → canceled。已终态返回 false。
func (r *Registry) Cancel(id string) bool {
	j, err := r.Get(id)
	if err != nil {
		return false
	}
	j.lock.Lock()
	defer j.lock.Unlock()
	if j.terminal || j.Status == StatusCanceled {
		return false
	}
	killProcessGroup(j.cmd)
	if j.cancel != nil {
		j.cancel()
	}
	j.Status = StatusCanceled
	j.Phase = "已取消"
	j.terminal = true
	j.FinishedAt = time.Now()
	j.appendLog("[Canceled] 用户取消，已终止进程组")
	return true
}

// fail 置错误终态（半成品文件由调用方决定是否删）。
func (r *Registry) fail(job *Job, msg string) {
	job.muGuard(func() {
		if job.terminal {
			return
		}
		job.Status = StatusError
		job.Phase = "失败"
		job.Error = msg
		job.terminal = true
		job.FinishedAt = time.Now()
		job.appendLog("[Error] " + msg)
	})
}

// ElapsedSeconds 已耗时（终态 = 定格值）。
func (j *Job) ElapsedSeconds() int {
	j.lock.Lock()
	defer j.lock.Unlock()
	end := j.FinishedAt
	if end.IsZero() {
		end = time.Now()
	}
	return int(end.Sub(j.StartedAt).Seconds())
}

// ResultInfo 成品下载信息：outPath 与下载文件名（<原名>_clean.mp4；原名净化由 API 层兜底）。
// path 为空串 = 任务不存在 / 未完成 / 成品已被清理。
func (r *Registry) ResultInfo(id string) (string, string) {
	j, err := r.Get(id)
	if err != nil {
		return "", ""
	}
	j.lock.Lock()
	defer j.lock.Unlock()
	if !j.terminal || j.Status != StatusDone || j.outPath == "" {
		return "", ""
	}
	base := strings.TrimSuffix(j.SrcName, filepath.Ext(j.SrcName))
	if base == "" {
		base = "video"
	}
	return j.outPath, base + "_clean.mp4"
}

// Snapshot 状态快照（API 响应形态，锁内拷贝）。
func (j *Job) Snapshot() map[string]any {
	j.lock.Lock()
	defer j.lock.Unlock()
	end := j.FinishedAt
	if end.IsZero() {
		end = time.Now()
	}
	tail := make([]string, len(j.LogTail))
	copy(tail, j.LogTail)
	return map[string]any{
		"job_id":             j.ID,
		"status":             j.Status,
		"phase":              j.Phase,
		"src_name":           j.SrcName,
		"device":             j.Device,
		"error":              j.Error,
		"processing_seconds": j.ProcessingSeconds,
		"elapsed_seconds":    int(end.Sub(j.StartedAt).Seconds()),
		"log_tail":           tail,
	}
}
