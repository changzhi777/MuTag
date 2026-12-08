import { useEffect, useState } from "react";
import { Alert, App, Button, Space, Upload } from "antd";
import { DownloadOutlined, ScissorOutlined, UploadOutlined } from "@ant-design/icons";
import { apiFormBlob } from "../../api/client";
import RectEditor, { type NormRect } from "./RectEditor";

// 图片去水印面板：上传（浏览器统一转 PNG，EXIF 归一）→ canvas 拖多框 → 同步调 IOPaint → 前后对比 + 下载。

type Loaded = { blob: Blob; url: string; w: number; h: number; name: string };

export default function ImagePanel({ available, reason }: { available: boolean; reason?: string }) {
  const { message } = App.useApp();
  const [src, setSrc] = useState<Loaded | null>(null);
  const [rects, setRects] = useState<NormRect[]>([]);
  const [result, setResult] = useState<{ blob: Blob; url: string } | null>(null);
  const [busy, setBusy] = useState(false);

  // 卸载时回收 objectURL
  useEffect(() => () => {
    if (src) URL.revokeObjectURL(src.url);
    if (result) URL.revokeObjectURL(result.url);
  }, [src, result]);

  const beforeUpload = (file: File) => {
    // 浏览器端统一转 PNG：EXIF 方向归一 + 消解「蒙版与图片同名」歧义（后端只收 PNG）
    createImageBitmap(file, { imageOrientation: "from-image" })
      .then((bmp) => {
        const c = document.createElement("canvas");
        c.width = bmp.width;
        c.height = bmp.height;
        c.getContext("2d")!.drawImage(bmp, 0, 0);
        c.toBlob((b) => {
          if (!b) {
            message.error("图片转码失败");
            return;
          }
          setSrc({ blob: b, url: URL.createObjectURL(b), w: bmp.width, h: bmp.height, name: file.name });
          setRects([]);
          setResult(null);
        }, "image/png");
      })
      .catch(() => message.error("无法读取该图片"));
    return false; // 手动接管上传
  };

  const submit = async () => {
    if (!src) return;
    if (rects.length === 0) {
      message.error("请先在预览上拖框框住水印");
      return;
    }
    const areaPct = rects.reduce((s, r) => s + r.w * r.h, 0);
    if (areaPct > 0.4) {
      message.warning("蒙版总面积超过画面 40%——框越大越慢且易毁图，建议贴着水印画（大框实测会把原图补成灰雾）");
    }
    // 归一化 → 自然像素（整数）
    const natural = rects.map((r) => ({
      x: Math.round(r.x * src.w), y: Math.round(r.y * src.h),
      w: Math.round(r.w * src.w), h: Math.round(r.h * src.h)
    }));
    const fd = new FormData();
    fd.append("file", new File([src.blob], "input.png", { type: "image/png" }));
    fd.append("rects", JSON.stringify(natural));
    setBusy(true);
    setResult(null);
    try {
      const blob = await apiFormBlob("/toolbox/image/remove", fd);
      setResult({ blob, url: URL.createObjectURL(blob) });
      message.success("去除完成");
    } catch (e: unknown) {
      message.error((e as Error).message || "处理失败");
    }
    setBusy(false);
  };

  const download = () => {
    if (!result) return;
    const a = document.createElement("a");
    a.href = result.url;
    a.download = (src?.name || "image").replace(/\.[^.]+$/, "") + "_clean.png";
    a.click();
  };

  if (!available) {
    return <Alert type="warning" showIcon message="本机未安装 IOPaint（图片去水印不可用）" description={reason} />;
  }

  return (
    <div>
      {!src && (
        <Upload.Dragger beforeUpload={beforeUpload} accept="image/*" disabled={busy} showUploadList={false}>
          <p className="ant-upload-drag-icon"><UploadOutlined /></p>
          <p className="ant-upload-text">拖入带水印的图片，或点击选择</p>
          <p className="ant-upload-hint">PNG/JPG，≤30MB，上传后自动转 PNG；然后用鼠标在预览上拖框框住水印</p>
        </Upload.Dragger>
      )}
      {src && (
        <>
          <Alert
            style={{ marginBottom: 12 }}
            type="info"
            showIcon
            message={`${src.name} · ${src.w}×${src.h}px`}
            description="在预览上拖框框住水印（可多个），框贴着水印画——框越大越慢且易毁图；点框可选中后拖角缩放，Delete 删除"
          />
          <RectEditor
            host={<img src={src.url} style={{ width: "100%", display: "block" }} alt="预览" />}
            rects={rects}
            onChange={setRects}
            disabled={busy}
            label="图片拖框"
          />
          <Space style={{ marginTop: 12 }} wrap>
            <Button type="primary" icon={<ScissorOutlined />} loading={busy} onClick={submit}>
              开始去除（预计 2~5 秒，框越大越慢）
            </Button>
            <Upload beforeUpload={beforeUpload} accept="image/*" showUploadList={false} disabled={busy}>
              <Button>换一张</Button>
            </Upload>
          </Space>
          {result && (
            <div style={{ marginTop: 16 }}>
              <div style={{ display: "flex", gap: 12 }}>
                <div style={{ flex: 1 }}>
                  <div style={{ fontSize: 12, color: "#64748b", marginBottom: 4 }}>原图（带水印）</div>
                  <img src={src.url} style={{ width: "100%", display: "block", border: "1px solid #e2e8f0" }} alt="原图" />
                </div>
                <div style={{ flex: 1 }}>
                  <div style={{ fontSize: 12, color: "#64748b", marginBottom: 4 }}>修复结果</div>
                  <img src={result.url} style={{ width: "100%", display: "block", border: "1px solid #e2e8f0" }} alt="结果" />
                </div>
              </div>
              <Button style={{ marginTop: 12 }} type="primary" icon={<DownloadOutlined />} onClick={download}>
                下载成品 PNG
              </Button>
            </div>
          )}
        </>
      )}
    </div>
  );
}
