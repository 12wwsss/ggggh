package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"coalrag/internal/store"
)

var contentKinds = map[string]bool{"article": true, "culture": true, "notice": true}

// topicOptions 是内容与题库共用的主题词表，保证「相关内容/相关题」能对上。
var topicOptions = []string{"顶板管理", "通风瓦斯", "机电运输", "防治水", "爆破", "职业健康", "通用"}

func validTopic(t string) bool {
	t = strings.TrimSpace(t)
	if t == "" {
		return false
	}
	for _, v := range topicOptions {
		if v == t {
			return true
		}
	}
	return false
}

// allTopics 是下拉与校验用的完整主题集合：内置主题 + 题库/内容里已使用的分类。
func (s *Server) allTopics(ctx context.Context) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	for _, v := range topicOptions {
		add(v)
	}
	for _, v := range s.Store.DistinctQuizCategories(ctx) {
		add(v)
	}
	for _, v := range s.Store.DistinctContentTopics(ctx) {
		add(v)
	}
	return out
}

// topicAllowed 允许内置主题与历史已用分类，避免老数据被判非法。
func (s *Server) topicAllowed(ctx context.Context, t string) bool {
	t = strings.TrimSpace(t)
	if validTopic(t) {
		return true
	}
	for _, v := range s.allTopics(ctx) {
		if v == t {
			return true
		}
	}
	return false
}

// listContent 管理端内容列表（含草稿与下架）。
func (s *Server) listContent(c *gin.Context) {
	kind := strings.TrimSpace(c.Query("kind"))
	if kind != "" && !contentKinds[kind] {
		fail(c, http.StatusBadRequest, "内容类型只能是 article、culture、notice")
		return
	}
	status := strings.TrimSpace(c.Query("status"))
	if status != "" && status != "draft" && status != "published" && status != "archived" {
		fail(c, http.StatusBadRequest, "状态只能是 draft、published、archived")
		return
	}
	list, err := s.Store.ListContent(c.Request.Context(), kind, status, 500)
	if err != nil {
		fail(c, http.StatusInternalServerError, "查询内容失败")
		return
	}
	ids := make([]string, 0, len(list))
	for _, it := range list {
		ids = append(ids, it.ID)
	}
	if m, err := s.Store.ContentQuestionsMap(c.Request.Context(), ids); err == nil {
		for i := range list {
			list[i].QuestionIDs = m[list[i].ID]
		}
	}
	ok(c, gin.H{"list": list, "total": len(list)})
}

type contentReq struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Cat     string `json:"cat"`
	Topic   string `json:"topic"`
	Title   string `json:"title"`
	Tag     string `json:"tag"`
	Summary string `json:"summary"`
	Body    string `json:"body"`
	Date    string `json:"date"`
	Cover   string `json:"cover"`
	Ask     string `json:"ask"`
	Minutes int    `json:"minutes"`
	Sort    int    `json:"sort"`
	Status  string `json:"status"`
	// QuestionIDs 是内容配套题目（可选，不选则按主题匹配）；
	// 用指针区分「没传」与「传空数组」，避免下架等局部更新把已有关联清空。
	QuestionIDs *[]int64 `json:"question_ids"`
}

// saveContent 新增或修改内容（安全文化、图文、宣贯解读）。
func (s *Server) saveContent(c *gin.Context) {
	var req contentReq
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "参数格式错误")
		return
	}
	if !contentKinds[req.Kind] {
		fail(c, http.StatusBadRequest, "内容类型只能是 article、culture、notice")
		return
	}
	if strings.TrimSpace(req.Title) == "" {
		fail(c, http.StatusBadRequest, "标题必填")
		return
	}
	status := req.Status
	if status == "" {
		status = "published"
	}
	if status != "draft" && status != "published" && status != "archived" {
		fail(c, http.StatusBadRequest, "状态只能是 draft、published、archived")
		return
	}
	cl := claims(c)

	// 编辑时保留未被本表单覆盖的字段（日期、图片等），避免整条被清空。
	payload := map[string]any{}
	if strings.TrimSpace(req.ID) != "" {
		if old, err := s.Store.GetContentItem(c.Request.Context(), req.ID); err == nil {
			payload = old
		}
	}
	body := make([]string, 0, 8)
	for _, line := range strings.Split(strings.ReplaceAll(req.Body, "\r\n", "\n"), "\n") {
		if p := strings.TrimSpace(line); p != "" {
			body = append(body, p)
		}
	}
	topic := strings.TrimSpace(req.Topic)
	if topic == "" {
		topic = "通用"
	}
	if !s.topicAllowed(c.Request.Context(), topic) {
		fail(c, http.StatusBadRequest, "主题必填，请从下拉里选择")
		return
	}
	payload["topic"] = topic
	payload["tag"] = strings.TrimSpace(req.Tag)
	payload["summary"] = strings.TrimSpace(req.Summary)
	payload["body"] = body
	if req.Cat != "" {
		payload["cat"] = req.Cat
	}
	if req.Date != "" {
		payload["date"] = req.Date
	}
	if req.Cover != "" {
		payload["cover"] = req.Cover
	}
	if req.Ask != "" {
		payload["ask"] = req.Ask
	}
	if req.Minutes > 0 {
		payload["minutes"] = req.Minutes
	}

	it := &store.ContentItem{
		ID: strings.TrimSpace(req.ID), Kind: req.Kind, Cat: strings.TrimSpace(req.Cat),
		Title: strings.TrimSpace(req.Title), Sort: req.Sort, Status: status, Payload: payload,
	}
	id, err := s.Store.UpsertContent(c.Request.Context(), it, cl.UserID)
	if err != nil {
		s.Log.Error("保存内容失败", "err", err)
		fail(c, http.StatusInternalServerError, "保存内容失败")
		return
	}
	warning := ""
	if req.QuestionIDs != nil {
		if err := s.Store.SetContentQuestions(c.Request.Context(), id, *req.QuestionIDs); err != nil {
			s.Log.Error("保存内容题目失败", "err", err)
			fail(c, http.StatusInternalServerError, "保存内容题目失败")
			return
		}
		if len(*req.QuestionIDs) == 0 {
			// 没手工指定题目时提示该主题有没有题，避免发布后“做不了题”
			if n, err := s.Store.CountPublishedQuestionsByCategory(c.Request.Context(), topic); err == nil && n == 0 {
				warning = "当前主题「" + topic + "」在题库里还没有已发布的题目，员工做题会按岗位兜底"
			}
		}
	}
	ok(c, gin.H{"id": id, "warning": warning})
}

func (s *Server) deleteContent(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		fail(c, http.StatusBadRequest, "id 参数无效")
		return
	}
	if err := s.Store.DeleteContent(c.Request.Context(), id); err != nil {
		fail(c, http.StatusNotFound, "内容不存在")
		return
	}
	ok(c, gin.H{"id": id})
}

// listCulture 员工端安全文化/图文列表，只返回已发布内容。
func (s *Server) listCulture(c *gin.Context) {
	kind := strings.TrimSpace(c.Query("kind"))
	if kind == "" {
		kind = "article"
	}
	if !contentKinds[kind] {
		fail(c, http.StatusBadRequest, "内容类型不合法")
		return
	}
	items, err := s.Store.ListContentItems(c.Request.Context(), kind, strings.TrimSpace(c.Query("cat")))
	if err != nil {
		fail(c, http.StatusInternalServerError, "内容加载失败")
		return
	}
	ok(c, gin.H{"items": items, "total": len(items)})
}

// getCultureItem 员工端内容详情，只返回已发布内容。
func (s *Server) getCultureItem(c *gin.Context) {
	item, err := s.Store.GetPublishedContent(c.Request.Context(), c.Param("id"))
	if err != nil {
		fail(c, http.StatusNotFound, "内容不存在或已下架")
		return
	}
	ok(c, gin.H{"item": item})
}
