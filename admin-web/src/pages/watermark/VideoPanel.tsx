import { useEffect, useRef, useState } from "react";
import { Alert, App, Badge, Button, Popconfirm, Progress, Space, Tag, Typography, Upload } from "antd";
import { DownloadOutlined, ScissorOutlined, UploadOutlined } from "@ant-design/icons";
import { api, apiDownload, apiForm, post } from "../../api/client";
import RectEditor, { type NormRect } from "./RectEditor";

// 视频去字幕面板：上传（原文件直传）→ 单框字幕带 → 异步任务（VSR sttn-auto）→
// 轮询阶段/耗时/日志尾 → 取消/下载。mount 时先拉任务列表恢复现场（刷新/切 Tab 不丢任务）。

type JobSnap = {
  job_id: string; status: string; phase: string; src_name: string;
  device: string; error?: string; processing_seconds: number;
  elapsed_seconds: number; log_tail: string[];
};

const POLL_MS = 3000;

const statusBadge = (s: string) => {
  switch (s) {
    case "queued": return <Badge status="default" text="排队中" />;
    case "processing": return <Badge status="processing" text="处理中" />;
    case "done": return <Badge status="success" text="完成" />;
    case "error": return <Badge status="error" text="失败" />;
    case "canceled": return <Badge status="warning" text="已取消" />;
    default: return s;
  }
};

export default function VideoPanel({ available, reason }: { available: boolean; reason?: string }) {
  const { message } = App.useApp();
  const [file, setFile] = useState<{ file: File; url: string; w: number; h: number } | null>(null);
  const [rect, setRect] = useState<NormRect[]>([]);
  const [job, setJob] = useState<JobSnap | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const timer = useRef<ReturnType<typeof setInterval> | null>(null);

  const stopPolling = () => {
    if (timer.current) {
      clearInterval(timer.current);
      timer.current = null;
    }
  };

  const pollOnce = async (id: string) => {
    try {
      const snap = await api<JobSnap>(`/toolbox/video/jobs/${id}`);
      setJob(snap);
      if (["done", "error", "canceled"].includes(snap.status)) {
        stopPolling();
        if (snap.status === "done") message.success("视频处理完成");
        if (snap.status === "error") message.error(`任务失败：${snap.error || "未知原因"}`);
      }
    } catch (e: unknown) {
      // 任务被服务重启清掉（404）等场景：停止轮询，状态里已有提示
      stopPolling();
      setJob((j) => (j ? { ...j, status: "error", error: (e as Error).message } : j));
    }
  };

  const startPolling = (id: string) => {
    stopPolling();
    void pollOnce(id);
    timer.current = setInterval(() => void pollOnce(id), POLL_MS);
  };

  // mount：恢复现场 + 卸载清 timer
  useEffect(() => {
    api<{ items: JobSnap[] }>("/toolbox/video/jobs")
      .then((r) => {
        const running = r.items.find((j) => !["done", "error", "canceled"].includes(j.status));
        if (running) {
          setJob(running);
          startPolling(running.job_id);
        } else if (r.items.length > 0) {
          setJob(r.items[0]);
        }
      })
      .catch(() => undefined);
    return stopPolling;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const beforeUpload = (f: File) => {
    const url = URL.createObjectURL(f);
    setFile({ file: f, url, w: 0, h: 0 });
    setRect([]);
    setJob(null);
    return false;
  };

  const submit = async () => {
    if (!file) return;
    if (rect.length === 0) {
      message.error("请先在预览上框住字幕区域");
      return;
    }
    const r = rect[0];
    const fd = new FormData();
    fd.append("file", file.file);
    fd.append("region", JSON.stringify({
      x: Math.round(r.x * (file.w || 1)), y: Math.round(r.y * (file.h || 1)),
      w: Math.round(r.w * (file.w || 1)), h: Math.round(r.h * (file.h || 1))
    }));
    setSubmitting(true);
    try {
      const created = await apiForm<{ job_id: string; status: string }>("/toolbox/video/jobs", fd);
      setJob({ job_id: created.job_id, status: created.status, phase: "排队中", src_name: file.file.name, device: "", error: "", processing_seconds: 0, elapsed_seconds: 0, log_tail: [] });
      startPolling(created.job_id);
      message.success("任务已提交");
    } catch (e: unknown) {
      message.error((e as Error).message || "提交失败");
    }
    setSubmitting(false);
  };

  const cancel = async () => {
    if (!job) return;
    try {
      await post(`/toolbox/video/jobs/${job.job_id}/cancel`, {});
      setJob({ ...job, status: "canceled", phase: "已取消" });
      stopPolling();
    } catch (e: unknown) {
      message.error((e as Error).message || "取消失败");
    }
  };

  const download = async () => {
    if (!job) return;
    try {
      const blob = await apiDownload(`/toolbox/video/jobs/${job.job_id}/result`);
      const a = document.createElement("a");
      a.href = URL.createObjectURL(blob);
      a.download = (job.src_name || "video").replace(/\.[^.]+$/, "") + "_clean.mp4";
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 30_000);
    } catch (e: unknown) {
      message.error((e as Error).message || "下载失败");
    }
  };

  if (!available) {
    return <Alert type="warning" showIcon message="本机未安装 VSR（视频去字幕不可用）" description={reason} />;
  }

  const running = job && ["queued", "processing"].includes(job.status);
  const estimate = job?.processing_seconds ? job.processing_seconds * 1.15 : 0;
  const pct = estimate > 0 ? Math.min(95, Math.round((job!.elapsed_seconds / estimate) * 100)) : 95;

  return (
    <div>
      {!file && (
        <Upload.Dragger beforeUpload={beforeUpload} accept="video/mp4,video/quicktime,video/x-m4v,video/x-matroska,video/avi" showUploadList={false} disabled={!!running}>
          <p className="ant-upload-drag-icon"><UploadOutlined /></p>
          <p className="ant-upload-text">拖入烧了硬字幕的视频，或点击选择</p>
          <p className="ant-upload-hint">MP4/MOV/MKV/AVI，≤500MB；固定字幕约 0.3 秒/帧（MPS），1 分钟 720p 约 7 分钟</p>
        </Upload.Dragger>
      )}
      {file && (
        <>
          <Alert
            style={{ marginBottom: 12 }}
            type="info"
            showIcon
            message={`${file.file.name}${file.w ? ` · ${file.w}×${file.h}px` : ""}`}
            description="在预览上框住字幕带（单框，框内每一帧都会被重绘）；提交后可切走，回来任务还在"
          />
          <RectEditor
            host={
              <video
                src={file.url}
                controls
                style={{ width: "100%", display: "block" }}
                onLoadedMetadata={(e) => {
                  const v = e.currentTarget;
                  setFile((f) => (f ? { ...f, w: v.videoWidth, h: v.videoHeight } : f));
                }}
              />
            }
            rects={rect}
            onChange={(r) => setRect(r.slice(-1))}
            maxRects={1}
            disabled={!!running || submitting}
            label="视频字幕区"
          />
          <Space style={{ marginTop: 12 }} wrap>
            <Button
              type="primary"
              icon={<ScissorOutlined />}
              loading={submitting || !!running}
              onClick={submit}
            >
              提交任务
            </Button>
            {!running && (
              <Upload beforeUpload={beforeUpload} showUploadList={false} accept="video/*">
                <Button>换一段</Button>
              </Upload>
            )}
          </Space>
        </>
      )}
      {job && (
        <div style={{ marginTop: 16, padding: 12, background: "#fff", border: "1px solid #e2e8f0", borderRadius: 8 }}>
          <Space style={{ marginBottom: 8 }} wrap>
            {statusBadge(job.status)}
            <Typography.Text type="secondary">
              {job.phase} · 已耗时 {job.elapsed_seconds}s
              {job.device && <Tag color={job.device === "MPS" ? "green" : "orange"}>{job.device}</Tag>}
              {job.processing_seconds > 0 && `（上次实跑 ${job.processing_seconds}s）`}
            </Typography.Text>
            {running && (
              <Popconfirm title="确定取消当前任务？" onConfirm={() => void cancel()}>
                <Button danger size="small">取消任务</Button>
              </Popconfirm>
            )}
            {job.status === "done" && (
              <Button type="primary" icon={<DownloadOutlined />} onClick={() => void download()}>
                下载成品
              </Button>
            )}
          </Space>
          {running && <Progress percent={pct} status="active" showInfo={false} />}
          {job.error && <Alert type="error" showIcon message={job.error} style={{ margin: "8px 0" }} />}
          {job.log_tail.length > 0 && (
            <pre style={{ margin: 0, maxHeight: 120, overflow: "auto", fontSize: 12, background: "#0f172a", color: "#e2e8f0", padding: 8, borderRadius: 6 }}>
              {job.log_tail.slice(-8).join("\n")}
            </pre>
          )}
        </div>
      )}
    </div>
  );
}
