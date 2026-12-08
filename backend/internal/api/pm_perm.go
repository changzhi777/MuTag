// pm_perm.go 项目模块权限：全公司可见，按角色限制编辑。
// 管理员全权；负责人仅改自己负责的项目及其里程碑、费用；财务管全部费用；只读不可写。
// 前端只做展示层隐藏，后端在处理器里逐接口校验。
package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"mutag/backend/internal/domain"
)

// pmActor 当前请求在项目模块里的操作者。
type pmActor struct {
	ID       int64
	Name     string
	Username string
	Role     domain.PmRole
}

// pmActorOf 取操作者；取不到角色（免鉴权形态）按管理员处理。
func pmActorOf(c *gin.Context) pmActor {
	a := pmActor{Name: actorOf(c), Role: domain.PmRoleAdmin}
	if v, ok := c.Get("actor_id"); ok {
		if id, ok := v.(int64); ok {
			a.ID = id
		}
	}
	if v, ok := c.Get("actor_username"); ok {
		a.Username, _ = v.(string)
	}
	if v, ok := c.Get("actor_role"); ok {
		if r, ok := v.(string); ok && r != "" {
			a.Role = domain.PmRole(r)
		}
	}
	return a
}

func pmIsAdmin(a pmActor) bool { return a.Role == domain.PmRoleAdmin }

// pmOwns 是否为该项目负责人（免鉴权形态 ID=0，不匹配任何人）。
func pmOwns(a pmActor, ownerAdminID int64) bool { return a.ID != 0 && a.ID == ownerAdminID }

// pmCanEditProject 能否改项目信息与里程碑：管理员，或该项目的负责人。
func pmCanEditProject(a pmActor, p *domain.PmProject) bool {
	return pmIsAdmin(a) || pmOwns(a, p.OwnerAdminID)
}

// pmCanEditExpense 能否记费用：管理员、财务，或该项目的负责人。
func pmCanEditExpense(a pmActor, p *domain.PmProject) bool {
	return pmCanEditProject(a, p) || a.Role == domain.PmRoleFinance
}

// pmForbid 越权统一 403。
func pmForbid(c *gin.Context, msg string) {
	c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": msg})
}

// pmIDParam 路径参数 id（非法直接 400 并返回 false）。
func pmIDParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(400, gin.H{"error": "id 非法"})
		return 0, false
	}
	return id, true
}

// pmCST 上海时区（东八区）——项目模块全部口径的时间基准。
var pmCST = time.FixedZone("CST", 8*3600)

// pmNow 上海时区的当前时间——「逾期」「临期」「自动落当天」类口径的基准。
func pmNow() time.Time {
	return time.Now().In(pmCST)
}

// pmToday 上海时区的当天（YYYY-MM-DD）。
func pmToday() string {
	return pmNow().Format("2006-01-02")
}

// pmValidDay 是否为合法的 YYYY-MM-DD。
func pmValidDay(s string) bool {
	if len(s) != 10 {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// pmIn 取值是否在枚举内。
func pmIn(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// pmValidRole 是否为合法的项目角色。
func pmValidRole(r string) bool {
	switch domain.PmRole(r) {
	case domain.PmRoleAdmin, domain.PmRoleOwner, domain.PmRoleFinance, domain.PmRoleViewer:
		return true
	}
	return false
}
