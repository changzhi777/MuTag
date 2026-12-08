package toolbox

// 蒙版生成：前端拖框矩形 → IOPaint 蒙版 PNG（白 = 修复区，黑 = 保留区）。
// IOPaint 约定：蒙版与图片同名、尺寸不同会自动缩放——后端统一命名 input.png 钉死同名规则。

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
)

// Rect 修复区域（自然像素坐标，左上原点）。
type Rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// BuildMaskPNG 生成 w×h 的蒙版 PNG，rects 逐个填白（越界部分自动裁剪）。
func BuildMaskPNG(w, h int, rects []Rect) ([]byte, error) {
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("非法画布尺寸 %dx%d", w, h)
	}
	img := image.NewGray(image.Rect(0, 0, w, h))
	white := color.Gray{Y: 255}
	for _, r := range rects {
		x0 := clampInt(r.X, 0, w)
		y0 := clampInt(r.Y, 0, h)
		x1 := clampInt(r.X+r.W, 0, w)
		y1 := clampInt(r.Y+r.H, 0, h)
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				img.SetGray(x, y, white)
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
