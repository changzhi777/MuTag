import { useEffect, useState } from "react";
import { Alert, Card, Tabs, Typography } from "antd";
import { api } from "../api/client";
import ImagePanel from "./watermark/ImagePanel";
import VideoPanel from "./watermark/VideoPanel";

// 工具箱 · 去水印页（规划 .claude/plan/toolbox-watermark.md）：
// 图片（IOPaint，拖多框同步）+ 视频（VSR sttn-auto，单框异步）双 Tab。
// mount 即探测工具可用性；未安装环境 Alert 告知 + 面板内禁用，布局保留不白屏。

type ToolStatus = {
  image_available: boolean;
  video_available: boolean;
  iopaint_path: string;
  vsr_repo: string;
  workdir: string;
  reason?: string;
};

export default function WatermarkPage() {
  const [status, setStatus] = useState<ToolStatus | null>(null);
  const [probeError, setProbeError] = useState("");

  useEffect(() => {
    api<ToolStatus>("/toolbox/status")
      .then(setStatus)
      .catch((e: unknown) => {
        setProbeError((e as Error).message);
        setStatus({ image_available: false, video_available: false, iopaint_path: "", vsr_repo: "", workdir: "", reason: "探测失败" });
      });
  }, []);

  const imgReason = status ? status.reason || `未找到 ${status.iopaint_path}（安装后重启服务自动点亮）` : "";
  const vidReason = status ? status.reason || `未找到 ${status.vsr_repo}（安装后重启服务自动点亮）` : "";

  return (
    <div>
      <Typography.Title level={4}>工具箱 · 去水印</Typography.Title>
      {status && !status.image_available && !status.video_available && (
        <Alert
          style={{ marginBottom: 12 }}
          type="warning"
          showIcon
          message="本机未安装去水印工具"
          description={
            probeError ||
            "图片需要 IOPaint、视频需要 VSR（含 Python 环境），两者均未检测到。工具属开发机自用能力，生产服务器呈此不可用态属设计行为。"
          }
        />
      )}
      <Card variant="borderless">
        <Tabs
          defaultActiveKey="image"
          items={[
            {
              key: "image",
              label: "图片去水印",
              children: <ImagePanel available={!!status?.image_available} reason={imgReason} />
            },
            {
              key: "video",
              label: "视频去字幕",
              children: <VideoPanel available={!!status?.video_available} reason={vidReason} />
            }
          ]}
        />
      </Card>
    </div>
  );
}
