package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"mutag/backend/internal/domain"
	"mutag/backend/internal/repo"
	"mutag/backend/internal/xlsxgen"
)

// assetDetail GET /api/v1/assets/:tagID —— 小程序/H5 共用的 JSON 数据源。
// 返回资产基本信息 + 履历（新→旧，上限 50 条）。
func assetDetail(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		tagID := c.Param("tagID")
		ctx := c.Request.Context()

		asset, err := d.Store.Assets().GetByTagID(ctx, tagID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "asset not found"})
			return
		}

		events, err := d.Store.Events().ListByAsset(ctx, asset.AssetID, 50)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "query events failed"})
			return
		}
		if len(events) == 0 {
			events = make([]domain.AssetEvent, 0)
		}

		c.JSON(http.StatusOK, gin.H{
			"asset":  asset,
			"events": events,
		})
	}
}

// health GET /healthz —— 存活探针（compose healthcheck / verify.sh 用）。
func health(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		status := gin.H{"status": "ok", "db": "up"}
		if err := d.DB.PingContext(ctx); err != nil {
			status["db"] = "down"
			status["status"] = "degraded"
		}
		c.JSON(http.StatusOK, status)
	}
}

// exportAssets GET /api/admin/assets/export.xlsx —— 台账全量导出（Size<=0 不分页），
// V1.19 全字段 + xlsxgen 带格式（冻结表头/序号·数量·金额数值型）。支持 ?keyword=&status= 透传当前筛选。
func (d Deps) exportAssets(c *gin.Context) {
	ctx := c.Request.Context()
	assets, _, err := d.Store.Assets().List(ctx, repo.AssetFilter{
		Keyword: strings.TrimSpace(c.Query("keyword")),
		Status:  c.Query("status"),
		Size:    0,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// 位置 id → "区域 → 点位" 路径（结构化位置展示优先，回退旧文本）
	locPath := map[int64]string{}
	if locs, err := d.Store.Locations().ListAll(ctx); err == nil {
		byID := map[int64]domain.Location{}
		for _, l := range locs {
			byID[l.ID] = l
		}
		for _, l := range locs {
			if l.ParentID != nil {
				if z, ok := byID[*l.ParentID]; ok {
					locPath[l.ID] = z.Name + " → " + l.Name
					continue
				}
			}
			locPath[l.ID] = l.Name
		}
	}

	statusCN := map[domain.AssetStatus]string{
		domain.AssetInUse: "在用", domain.AssetIdle: "闲置", domain.AssetRepair: "维修中",
		domain.AssetBorrow: "借出", domain.AssetScrap: "报废",
	}
	txt := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	day := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.Format("2006-01-02")
	}
	priceVal := func(p *float64) any { // 金额列数值型（Money 语义）
		if p == nil {
			return ""
		}
		return *p
	}

	cols := []xlsxgen.Column{
		{Name: "业务序号"}, {Name: "码号"}, {Name: "名称"}, {Name: "分类"}, {Name: "型号"},
		{Name: "SN"}, {Name: "品牌"}, {Name: "数量"}, {Name: "原值", Money: true}, {Name: "部门编码"},
		{Name: "保管人"}, {Name: "保管人电话"}, {Name: "安装位置"}, {Name: "单位"},
		{Name: "状态"}, {Name: "所属设备"}, {Name: "采购日期"}, {Name: "维保到期"}, {Name: "备注"},
	}
	rows := make([][]any, 0, len(assets))
	for _, a := range assets {
		loc := ""
		if a.LocationID != nil {
			loc = locPath[*a.LocationID]
		}
		if loc == "" {
			loc = txt(a.Location)
		}
		rows = append(rows, []any{
			a.Seq, a.TagID, a.Name, txt(a.Category), txt(a.Model),
			txt(a.Sn), txt(a.Brand), a.Qty, priceVal(a.Price), txt(a.DeptID),
			txt(a.Keeper), txt(a.KeeperPhone), loc, txt(a.Unit),
			statusCN[a.Status], txt(a.ParentTagID), day(a.BuyDate), day(a.WarrantyUntil), txt(a.Remark),
		})
	}

	buf, _, err := xlsxgen.BuildWorkbookBytes("资产台账", "青沐码资产台账", nil, cols, colNames(cols), rows)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "生成 XLSX 失败: " + err.Error()})
		return
	}
	c.Header("Content-Disposition", `attachment; filename="mutag_assets.xlsx"`)
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", buf)
}

// colNames 列定义 → 表头文字。
func colNames(cols []xlsxgen.Column) []string {
	names := make([]string, 0, len(cols))
	for _, c := range cols {
		names = append(names, c.Name)
	}
	return names
}
