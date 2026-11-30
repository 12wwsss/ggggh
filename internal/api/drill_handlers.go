package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"coalrag/internal/model"
	"coalrag/internal/store"
)

type drillReq struct {
	Title    string   `json:"title" binding:"required"`
	ImageURL string   `json:"image_url" binding:"required"`
	Options  []string `json:"options" binding:"required"`
	Answer   int      `json:"answer"`
	Analysis string   `json:"analysis"`
	Post     string   `json:"post"`
	Level    string   `json:"level"`
	Status   string   `json:"status"`
}

func (s *Server) listDrills(c *gin.Context) {
	p, size, offset := pageParams(c)
	status := c.Query("status")
	cl := claims(c)
	post := ""
	if cl.Role != model.RoleAdmin && cl.Role != model.RoleSafety {
		if u, err := s.Store.GetUserByID(c.Request.Context(), cl.UserID); err == nil {
			post = u.Post
		}
	}
	list, total, err := s.Store.ListDrills(c.Request.Context(), post, status, size, offset)
	if err != nil {
		fail(c, http.StatusInternalServerError, "查询辨识训练失败")
		return
	}
	// 员工列表不下发答案与解析，作答后再由 answer 接口返回
	if cl.Role != model.RoleAdmin && cl.Role != model.RoleSafety && cl.Role != model.RoleTrainer {
		for i := range list {
			list[i].Answer = -1
			list[i].Analysis = ""
		}
	}
	paged(c, list, total, p, size)
}

func (s *Server) createDrill(c *gin.Context) {
	var req drillReq
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Options) < 2 {
		fail(c, http.StatusBadRequest, "题干、图片与至少两个选项必填")
		return
	}
	if req.Answer < 0 || req.Answer >= len(req.Options) {
		fail(c, http.StatusBadRequest, "正确答案超出选项范围")
		return
	}
	if req.Level == "" {
		req.Level = "normal"
	}
	if req.Status == "" {
		req.Status = "published"
	}
	id, err := s.Store.CreateDrill(c.Request.Context(), &store.HazardDrill{
		Title: req.Title, ImageURL: req.ImageURL, Options: req.Options, Answer: req.Answer,
		Analysis: req.Analysis, Post: strings.TrimSpace(req.Post), Level: req.Level, Status: req.Status,
	})
	if err != nil {
		fail(c, http.StatusInternalServerError, "新建辨识训练失败")
		return
	}
	ok(c, gin.H{"id": id})
}

func (s *Server) updateDrill(c *gin.Context) {
	id, okID := idParam(c)
	if !okID {
		return
	}
	var req drillReq
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Options) < 2 {
		fail(c, http.StatusBadRequest, "题干、图片与至少两个选项必填")
		return
	}
	if req.Answer < 0 || req.Answer >= len(req.Options) {
		fail(c, http.StatusBadRequest, "正确答案超出选项范围")
		return
	}
	if req.Level == "" {
		req.Level = "normal"
	}
	if req.Status == "" {
		req.Status = "published"
	}
	err := s.Store.UpdateDrill(c.Request.Context(), &store.HazardDrill{
		ID: id, Title: req.Title, ImageURL: req.ImageURL, Options: req.Options, Answer: req.Answer,
		Analysis: req.Analysis, Post: strings.TrimSpace(req.Post), Level: req.Level, Status: req.Status,
	})
	if err != nil {
		fail(c, http.StatusInternalServerError, "修改辨识训练失败")
		return
	}
	ok(c, gin.H{"id": id})
}

func (s *Server) deleteDrill(c *gin.Context) {
	id, okID := idParam(c)
	if !okID {
		return
	}
	if err := s.Store.DeleteDrill(c.Request.Context(), id); err != nil {
		fail(c, http.StatusNotFound, "训练题不存在")
		return
	}
	ok(c, gin.H{"id": id})
}

func (s *Server) answerDrill(c *gin.Context) {
	id, okID := idParam(c)
	if !okID {
		return
	}
	var req struct {
		Choice int `json:"choice"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Choice < 0 {
		fail(c, http.StatusBadRequest, "请选择一个答案")
		return
	}
	d, err := s.Store.GetDrill(c.Request.Context(), id)
	if err != nil {
		fail(c, http.StatusNotFound, "训练题不存在")
		return
	}
	cl := claims(c)
	correct := req.Choice == d.Answer
	if _, err := s.Store.AddDrillRecord(c.Request.Context(), &store.HazardDrillRecord{
		DrillID: id, UserID: cl.UserID, Choice: req.Choice, Correct: correct,
	}); err != nil {
		s.Log.Error("记录辨识作答失败", "err", err)
	}
	ok(c, gin.H{"correct": correct, "answer": d.Answer, "analysis": d.Analysis})
}

// ---------- 参数适配 ----------

// compatDrills 小程序：训练列表 + 本人完成情况。
func (s *Server) compatDrills(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	post := ""
	if u.Role != model.RoleAdmin && u.Role != model.RoleSafety {
		post = u.Post
	}
	list, _, err := s.Store.ListDrills(c.Request.Context(), post, "published", 100, 0)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "训练列表加载失败"})
		return
	}
	done, correct, _ := s.Store.DrillStats(c.Request.Context(), u.ID)
	doneMap, _ := s.Store.DrillDoneMap(c.Request.Context(), u.ID)
	items := make([]gin.H, 0, len(list))
	for _, d := range list {
		item := gin.H{
			"id": d.ID, "title": d.Title, "image": d.ImageURL, "options": d.Options,
			"level": d.Level, "post": d.Post,
		}
		if v, ok := doneMap[d.ID]; ok {
			item["done"] = v
		}
		items = append(items, item)
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "items": items, "done": done, "correct": correct, "total": len(list)})
}

// compatAnswerDrill 小程序作答。
func (s *Server) compatAnswerDrill(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	var req struct {
		ID     int64 `json:"id"`
		Choice int   `json:"choice"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.ID <= 0 || req.Choice < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "message": "参数不正确"})
		return
	}
	d, err := s.Store.GetDrill(c.Request.Context(), req.ID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"ok": false, "message": "训练题不存在"})
		return
	}
	correct := req.Choice == d.Answer
	_, _ = s.Store.AddDrillRecord(c.Request.Context(), &store.HazardDrillRecord{
		DrillID: req.ID, UserID: u.ID, Choice: req.Choice, Correct: correct,
	})
	c.JSON(http.StatusOK, gin.H{
		"ok": true, "correct": correct, "answer": d.Answer, "analysis": d.Analysis,
	})
}
