// pm_dict.go 项目字典 API（0010）：所属部门 / 项目类型 / 费用科目 / 支付方式等选项后台可配置。
// 纪律：字典项只能停用不能删——存量数据保留取值；停用项对新数据不可选（校验见 pmCheckDict）。
package api

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"mutag/backend/internal/domain"
)

// pmDictLabels 字典类型 → 中文名；同时是可维护类型的白名单。
var pmDictLabels = map[string]string{
	domain.PmDictDept:            "所属部门",
	domain.PmDictPtype:           "项目类型",
	domain.PmDictExpenseCategory: "费用科目",
	domain.PmDictPayMethod:       "支付方式",
}

// pmValidDictValue 取值只允许字母 / 数字 / 下划线 / 短横线（会进 JSON、URL 与导出）。
func pmValidDictValue(v string) bool {
	for _, r := range v {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return false
		}
	}
	return v != ""
}

// pmDictList GET /api/admin/pm/dicts —— 按类型分组；默认只回启用项，?all=1 含停用项。
func (d Deps) pmDictList(c *gin.Context) {
	items, err := d.Store.PmDicts().ListAll(c.Request.Context())
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	all := c.Query("all") == "1"
	out := map[string][]domain.PmDict{}
	for _, t := range domain.PmDictTypes {
		out[t] = []domain.PmDict{}
	}
	for _, it := range items {
		if (all || it.Active != 0) && out[it.DictType] != nil {
			out[it.DictType] = append(out[it.DictType], it)
		}
	}
	c.JSON(200, out)
}

// pmDictUpsert PUT /api/admin/pm/dicts/:type —— 整类保存（仅项目管理员）：
// 载荷里的项新增或更新，载荷里没出现的既有项停用。只填显示名的项由服务端生成取值；
// active 缺省视为启用（新增项不必带），显式传 0 表示停用。
func (d Deps) pmDictUpsert(c *gin.Context) {
	if !pmIsAdmin(pmActorOf(c)) {
		pmForbid(c, "仅项目管理员可维护字典")
		return
	}
	dictType := c.Param("type")
	if _, ok := pmDictLabels[dictType]; !ok {
		c.JSON(400, gin.H{"error": "字典类型非法"})
		return
	}
	var req struct {
		Items []struct {
			Value  string `json:"value"`
			Label  string `json:"label"`
			Sort   int    `json:"sort"`
			Active *int   `json:"active"`
		} `json:"items"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	if len(req.Items) > 100 {
		c.JSON(400, gin.H{"error": "单个字典最多 100 项"})
		return
	}
	items := make([]domain.PmDict, 0, len(req.Items))
	seen, stamp := map[string]bool{}, time.Now().UnixNano()
	for i := range req.Items {
		it := domain.PmDict{
			Value: strings.TrimSpace(req.Items[i].Value), Label: strings.TrimSpace(req.Items[i].Label),
			Sort: req.Items[i].Sort, Active: 1,
		}
		if req.Items[i].Active != nil {
			it.Active = *req.Items[i].Active
		}
		switch {
		case it.Label == "":
			c.JSON(400, gin.H{"error": fmt.Sprintf("第 %d 项缺少显示名", i+1)})
			return
		case utf8.RuneCountInString(it.Value) > 32 || utf8.RuneCountInString(it.Label) > 32:
			c.JSON(400, gin.H{"error": "取值与显示名均不超过 32 个字符"})
			return
		}
		if it.Value == "" {
			it.Value = "c" + strconv.FormatInt(stamp+int64(i), 36)
		}
		if !pmValidDictValue(it.Value) {
			c.JSON(400, gin.H{"error": "取值只能用字母、数字、下划线与短横线：" + it.Value})
			return
		}
		if seen[it.Value] {
			c.JSON(400, gin.H{"error": "取值重复：" + it.Value})
			return
		}
		seen[it.Value] = true
		items = append(items, it)
	}
	if err := d.Store.PmDicts().UpsertType(c.Request.Context(), dictType, items); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, gin.H{"ok": true})
}
