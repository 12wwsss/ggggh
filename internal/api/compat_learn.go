package api

import (
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"coalrag/internal/model"
	"coalrag/internal/store"
)

func letterIndex(ans string) int {
	ans = strings.ToUpper(strings.TrimSpace(ans))
	if ans == "" {
		return 0
	}
	idx := int(ans[0] - 'A')
	if idx < 0 || idx > 25 {
		return 0
	}
	return idx
}

// optionText 取选项文字（去前缀，越界返回空）。
func optionText(opts []string, idx int) string {
	clean := store.StripOptionPrefix(opts)
	if idx < 0 || idx >= len(clean) {
		return ""
	}
	return clean[idx]
}

// examDetail 交卷/回看用的逐题结果，带“你选”和“正确”的文字。
func examDetail(q model.QuizQuestion, letter string) gin.H {
	d := questionJSON(q, true)
	ok := letter != "" && strings.EqualFold(letter, q.Answer)
	d["ok"] = ok
	d["your"] = letter
	right := optionText(q.Options, letterIndex(q.Answer))
	d["right"] = right
	picked := ""
	if letter != "" {
		picked = optionText(q.Options, letterIndex(letter))
	}
	d["picked"] = picked
	return d
}

func questionJSON(q model.QuizQuestion, withAnswer bool) gin.H {
	h := gin.H{
		"id": q.ID,
		"q":  q.Stem,
		"o":  store.StripOptionPrefix(q.Options),
	}
	if withAnswer {
		h["a"] = letterIndex(q.Answer)
		h["e"] = q.Analysis
		h["c"] = ""
		h["job"] = ""
	}
	return h
}

// compatQuestionBank 小程序题库：/api/questions?job=&count=&all=1&c=
func (s *Server) compatQuestionBank(c *gin.Context) {
	job := strings.TrimSpace(c.Query("job"))
	if job == "全部" || job == "通用" {
		job = ""
	}
	count, _ := strconv.Atoi(c.Query("count"))
	if count <= 0 {
		count = 5
	}
	all := c.Query("all") == "1"
	daily := c.Query("daily") == "1"
	list, err := s.Store.ListCompatQuestions(c.Request.Context(), job, strings.TrimSpace(c.Query("c")), all, daily, count)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "题库加载失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, q := range list {
		items = append(items, gin.H{
			"id": q.ID, "q": q.Stem, "o": q.Options, "a": letterIndex(q.Answer),
			"e": q.Analysis, "c": q.Category, "job": q.Job,
		})
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "items": items})
}

// compatQuestionGroups 按岗位分组。
func (s *Server) compatQuestionGroups(c *gin.Context) {
	groups, err := s.Store.CompatQuestionGroups(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "分组加载失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "groups": groups, "items": groups})
}

// compatQuizSubmit 记录一次练题成绩。
func (s *Server) compatQuizSubmit(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	var req struct {
		Score  int               `json:"score"`
		Total  int               `json:"total"`
		Job    string            `json:"job"`
		Notice json.RawMessage   `json:"notice"`
		Wrong  []json.RawMessage `json:"wrong"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "message": "参数不正确"})
		return
	}
	raw := []byte("[]")
	if len(req.Wrong) > 0 {
		b, _ := json.Marshal(req.Wrong)
		raw = b
	}
	var broadcastID *int64
	if len(req.Notice) > 0 {
		raw := strings.Trim(strings.TrimSpace(string(req.Notice)), `"`)
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			broadcastID = &id
		}
	}
	if err := s.Store.AddQuizAttempt(c.Request.Context(), u.ID, req.Job, req.Score, req.Total, raw, broadcastID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "记录失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "score": req.Score, "total": req.Total})
}

// compatQuizStats 答题统计。
func (s *Server) compatQuizStatsReal(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	attempts, best, bestPct, avgPct, passRate, err := s.Store.QuizAttemptStatsFull(c.Request.Context(), u.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "统计失败"})
		return
	}
	mine := gin.H{
		"attempts": attempts, "best": best, "bestPct": bestPct,
		"avg": int(math.Round(avgPct)), "passRate": int(math.Round(passRate)),
	}
	c.JSON(http.StatusOK, gin.H{
		"ok": true, "mine": mine,
		"byTeam": []any{}, "passRate": passRate / 100, "total": attempts,
	})
}

// compatTraining 新员工带培计划。
// 徒弟看自己的计划；师傅看自己带的人（可能多个）。两种身份都可能同时存在。
func (s *Server) compatTraining(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	ctx := c.Request.Context()
	items := []gin.H{}
	seen := map[int64]bool{}

	add := func(plan *store.TrainingPlan, asMentor bool) {
		if plan == nil || seen[plan.ID] {
			return
		}
		seen[plan.ID] = true
		stages := make([]gin.H, 0, len(plan.Stages))
		for _, st := range plan.Stages {
			stages = append(stages, gin.H{
				"id": st.ID, "name": st.Week, "goal": st.Goal, "tasks": st.Tasks, "done": st.Done,
			})
		}
		weak := []any{}
		if !asMentor {
			if n, err := s.Store.WrongCount(ctx, u.ID); err == nil && n > 0 {
				weak = append(weak, gin.H{"title": "错题待巩固", "from": "错题本 " + strconv.Itoa(n) + " 道"})
			}
		}
		canWrite := u.Role == model.RoleAdmin || u.Role == model.RoleSafety || u.Role == model.RoleTrainer ||
			(plan.MentorUserID != nil && *plan.MentorUserID == u.ID)
		notes := []gin.H{}
		if list, err := s.Store.ListTrainingNotes(ctx, plan.ID); err == nil {
			for _, n := range list {
				notes = append(notes, gin.H{
					"id": n.ID, "kind": n.Kind, "period": n.Period, "content": n.Content,
					"author": n.Author, "at": n.CreatedAt.Format("01-02 15:04"),
				})
			}
		}
		items = append(items, gin.H{
			"id": plan.ID, "title": plan.Title, "mentor": plan.Mentor,
			"mentorUserId": plan.MentorUserID, "userName": plan.UserName, "deptName": plan.DeptName,
			"asMentor": asMentor, "totalWeeks": plan.TotalWeeks, "target": plan.Target,
			"status": plan.Status, "stages": stages, "weakPoints": weak,
			"canWrite": canWrite, "notes": notes,
		})
	}

	// 我是徒弟：自己的计划（取最新一份）
	if plan, err := s.Store.GetTrainingPlan(ctx, u.ID); err == nil {
		add(plan, false)
	}
	// 我是师傅：我带的人，可能有多个
	if plans, _, err := s.Store.ListTrainingPlansScoped(ctx, nil, &u.ID, 20, 0); err == nil {
		for i := range plans {
			full, err := s.Store.GetTrainingPlanByID(ctx, plans[i].ID)
			if err == nil {
				add(full, true)
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "plans": items})
}

// compatWrongList 错题本列表。
func (s *Server) compatWrongList(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	list, err := s.Store.ListWrongQuestions(c.Request.Context(), u.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "错题本加载失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, w := range list {
		items = append(items, gin.H{
			"id": w.ID, "q": w.Stem, "o": w.Options, "a": letterIndex(w.Answer),
			"e": w.Analysis, "c": w.Category, "job": w.Job, "times": w.Times,
		})
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "items": items})
}

// compatWrongSet 答错收录 / 答对移出。
func (s *Server) compatWrongSet(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	var req struct {
		ID int64 `json:"id"`
		OK bool  `json:"ok"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.ID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "message": "参数不正确"})
		return
	}
	if err := s.Store.SetWrongQuestion(c.Request.Context(), u.ID, req.ID, req.OK); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "保存失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// compatExamRecords 我的历次考试（按试卷）。
func (s *Server) compatExamRecords(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	var paperID *int64
	if v := c.Query("paperId"); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil && id > 0 {
			paperID = &id
		}
	}
	recs, _, err := s.Store.ListExamRecords(c.Request.Context(), paperID, nil, &u.ID, 50, 0)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "查询失败"})
		return
	}
	items := make([]gin.H, 0, len(recs))
	for _, r := range recs {
		if r.Status == "in_progress" {
			continue
		}
		at := ""
		if r.SubmittedAt != nil {
			at = r.SubmittedAt.Format("01-02 15:04")
		}
		items = append(items, gin.H{
			"id": r.ID, "paper_id": r.PaperID, "score": r.Score, "passed": r.Passed,
			"attempt_no": r.AttemptNo, "submittedAt": at,
		})
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "items": items})
}

// compatExamReview 回看某次答卷。
func (s *Server) compatExamReview(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "message": "参数不正确"})
		return
	}
	rec, err := s.Store.GetExamRecordByID(c.Request.Context(), id)
	if err != nil || rec.UserID != u.ID {
		c.JSON(http.StatusNotFound, gin.H{"ok": false, "message": "记录不存在"})
		return
	}
	paper, err := s.Store.GetPaper(c.Request.Context(), rec.PaperID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "试卷不存在"})
		return
	}
	qs, err := s.Store.ListQuizQuestions(c.Request.Context(), nil, paper.QuestionIDs)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "题目缺失"})
		return
	}
	detail := make([]gin.H, 0, len(qs))
	for _, q := range qs {
		letter := rec.Answers[strconv.FormatInt(q.ID, 10)]
		d := examDetail(q, letter)
		detail = append(detail, d)
	}
	c.JSON(http.StatusOK, gin.H{
		"ok": true, "result": gin.H{
			"score": rec.Score, "passed": rec.Passed, "attempt_no": rec.AttemptNo,
			"total_score": paper.TotalScore, "pass_score": paper.PassScore,
		},
		"detail": detail,
	})
}

// compatLearnItems 学习清单（含本人完成状态）。
func (s *Server) compatLearnItems(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	var dept *int64
	if u.DeptID != nil {
		dept = u.DeptID
	}
	post := ""
	if u.Role != model.RoleAdmin && u.Role != model.RoleSafety {
		post = u.Post
	}
	list, _, err := s.Store.ListLearnItems(c.Request.Context(), "published", dept, post, 100, 0)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "学习清单加载失败"})
		return
	}
	recs, _, _ := s.Store.ListLearnRecords(c.Request.Context(), nil, &u.ID, nil, 500, 0)
	byItem := map[int64]model.LearnRecord{}
	for _, r := range recs {
		byItem[r.ItemID] = r
	}
	assigns, _ := s.Store.LearnAssignmentsForUser(c.Request.Context(), u.Post, u.DeptID)
	today := time.Now().Format("2006-01-02")
	items := make([]gin.H, 0, len(list))
	for _, it := range list {
		r := byItem[it.ID]
		due := assigns[it.ID]
		required := it.Required || due != ""
		overdue := due != "" && due < today && r.Status != "completed"
		items = append(items, gin.H{
			"id": it.ID, "title": it.Title, "category": it.Category, "post": it.Post,
			"content": it.Content, "clause_refs": it.ClauseRefs,
			"status": r.Status, "progress": r.Progress, "required": required,
			"due_at": due, "overdue": overdue,
		})
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "items": items})
}

// compatLearnItemDetail 学习详情 + 本人进度。
func (s *Server) compatLearnItemDetail(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "message": "参数不正确"})
		return
	}
	it, err := s.Store.GetLearnItem(c.Request.Context(), id)
	if err != nil || it.Status != "published" {
		c.JSON(http.StatusNotFound, gin.H{"ok": false, "message": "学习条目不存在"})
		return
	}
	rec, _ := s.Store.GetLearnRecord(c.Request.Context(), id, u.ID)
	c.JSON(http.StatusOK, gin.H{"ok": true, "item": it, "record": rec})
}

// compatLearnProgress 保存学习进度（100 即完成）。
func (s *Server) compatLearnProgress(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "message": "参数不正确"})
		return
	}
	var req struct {
		Progress    int `json:"progress"`
		DurationSec int `json:"duration_sec"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "message": "参数不正确"})
		return
	}
	rec, err := s.Store.SaveLearnProgress(c.Request.Context(), id, u.ID, req.Progress, req.DurationSec)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "保存失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "record": rec})
}

// compatNoticeList 制度宣贯：以 broadcast_task 为准，带本人签收状态。
func (s *Server) compatNoticeList(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	list, err := s.Store.ListMyBroadcasts(c.Request.Context(), u.ID, false)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "宣贯加载失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, t := range list {
		deadline := ""
		if t.Deadline != nil {
			deadline = t.Deadline.Format("01-02")
		}
		acked := t.MyStatus == "ack"
		rate := 0
		if acked {
			rate = 100
		}
		// 配套答题题量：指定了题目就用指定数量，否则按岗位可抽题数
		qn := len(t.QuestionIDs)
		if qn == 0 {
			if n, err := s.Store.CountQuestionsForPosts(c.Request.Context(), postsOf(u)); err == nil {
				qn = n
				if qn > 99 {
					qn = 99
				}
			}
		}
		items = append(items, gin.H{
			"id": t.ID, "tag": "宣贯", "title": t.Title, "deadline": deadline,
			"body": []string{t.Content}, "points": []string{},
			"done":  map[bool]int{true: 1, false: 0}[acked],
			"total": 1, "rate": rate, "teams": []any{}, "questions": qn,
			"require_ack": t.RequireAck, "my_status": t.MyStatus,
		})
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "items": items})
}

// compatNoticeAck 宣贯签收。
func (s *Server) compatNoticeAck(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	var req struct {
		ID int64 `json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.ID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "message": "参数不正确"})
		return
	}
	if err := s.Store.AckBroadcast(c.Request.Context(), req.ID, u.ID, true); err != nil {
		c.JSON(http.StatusConflict, gin.H{"ok": false, "message": "签收失败，可能不是这条宣贯的接收人"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "status": "ack"})
}

func (s *Server) compatExamList(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	var dept *int64
	if u.DeptID != nil {
		dept = u.DeptID
	}
	posts := []string{}
	if u.Role != model.RoleAdmin && u.Role != model.RoleSafety {
		posts = postsOf(u)
	}
	papers, _, err := s.Store.ListPapers(c.Request.Context(), "published", dept, posts, 50, 0)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "查询失败"})
		return
	}
	records, _ := s.Store.ListMyExamRecords(c.Request.Context(), u.ID)
	byPaper := map[int64][]model.ExamRecord{}
	for _, r := range records {
		byPaper[r.PaperID] = append(byPaper[r.PaperID], r)
	}
	items := make([]gin.H, 0, len(papers))
	for _, p := range papers {
		recs := byPaper[p.ID]
		attempts := 0
		status := "todo"
		lastScore := 0
		passed := false
		submittedAt := ""
		for _, r := range recs {
			if r.Status == "in_progress" {
				continue
			}
			attempts++
			lastScore = r.Score
			if r.SubmittedAt != nil {
				submittedAt = r.SubmittedAt.Format("01-02 15:04")
			}
			if r.Passed {
				passed = true
			}
		}
		maxAttempts := p.MaxAttempts
		if maxAttempts <= 0 {
			maxAttempts = 1
		}
		if attempts >= maxAttempts {
			status = "done"
		}
		items = append(items, gin.H{
			"id": p.ID, "title": p.Title, "job": p.Job, "questions": len(p.QuestionIDs),
			"minutes": p.DurationMin, "pass": p.PassScore, "total_score": p.TotalScore,
			"status": status, "attempts": attempts, "max_attempts": maxAttempts,
			"score": lastScore, "passed": passed, "mine": true,
			"submittedAt": submittedAt,
			"note":        "已考 " + strconv.Itoa(attempts) + "/" + strconv.Itoa(maxAttempts) + " 次",
		})
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "items": items})
}

// compatExamStart 开始考试，返回 sessionId 与题目。
func (s *Server) compatExamStart(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	var req struct {
		ExamID int64  `json:"examId"`
		Job    string `json:"job"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.ExamID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "message": "参数不正确"})
		return
	}
	paper, err := s.Store.GetPaper(c.Request.Context(), req.ExamID)
	if err != nil || paper.Status != "published" {
		c.JSON(http.StatusNotFound, gin.H{"ok": false, "message": "试卷不存在或未发布"})
		return
	}
	if len(paper.DeptIDs) > 0 {
		okDept := false
		for _, d := range paper.DeptIDs {
			if u.DeptID != nil && d == *u.DeptID {
				okDept = true
			}
		}
		if !okDept {
			c.JSON(http.StatusForbidden, gin.H{"ok": false, "message": "这份试卷不是发给你所在区队的"})
			return
		}
	}
	if paper.Job != "" && !containsStr(postsOf(u), paper.Job) {
		c.JSON(http.StatusForbidden, gin.H{"ok": false, "message": "这份试卷只发给「" + paper.Job + "」岗位"})
		return
	}
	rec, err := s.Store.StartExam(c.Request.Context(), paper.ID, u.ID, paper.MaxAttempts)
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"ok": false, "message": "考试次数已用完"})
		return
	}
	if rec.Status != "in_progress" {
		c.JSON(http.StatusConflict, gin.H{"ok": false, "message": "这份试卷已交卷"})
		return
	}
	qs, err := s.Store.ListQuizQuestions(c.Request.Context(), nil, paper.QuestionIDs)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "题目加载失败"})
		return
	}
	questions := make([]gin.H, 0, len(qs))
	for _, q := range qs {
		questions = append(questions, questionJSON(q, false))
	}
	deadline := rec.StartedAt.Add(time.Duration(paper.DurationMin) * time.Minute)
	c.JSON(http.StatusOK, gin.H{
		"ok": true, "sessionId": rec.ID, "title": paper.Title,
		"questions": questions, "total": len(questions),
		"minutes": paper.DurationMin, "deadline": deadline.UnixMilli(),
	})
}

// compatExamSubmit 交卷判分。
func (s *Server) compatExamSubmit(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	var req struct {
		SessionID int64 `json:"sessionId"`
		Answers   []int `json:"answers"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.SessionID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "message": "参数不正确"})
		return
	}
	rec, err := s.Store.GetExamRecordByID(c.Request.Context(), req.SessionID)
	if err != nil || rec.UserID != u.ID {
		c.JSON(http.StatusNotFound, gin.H{"ok": false, "message": "考试记录不存在"})
		return
	}
	if rec.Status != "in_progress" {
		c.JSON(http.StatusConflict, gin.H{"ok": false, "message": "已交卷，不能重复提交"})
		return
	}
	paper, err := s.Store.GetPaper(c.Request.Context(), rec.PaperID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "试卷不存在"})
		return
	}
	qs, err := s.Store.ListQuizQuestions(c.Request.Context(), nil, paper.QuestionIDs)
	if err != nil || len(qs) == 0 {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "题目缺失"})
		return
	}
	per := paper.TotalScore / len(qs)
	remainder := paper.TotalScore % len(qs)
	score := 0
	answers := make(map[string]string, len(qs))
	detail := make([]gin.H, 0, len(qs))
	for i, q := range qs {
		letter := ""
		if i < len(req.Answers) && req.Answers[i] >= 0 && req.Answers[i] < 6 {
			letter = string(rune('A' + req.Answers[i]))
			answers[strconv.FormatInt(q.ID, 10)] = letter
		}
		ok := strings.EqualFold(letter, q.Answer) && letter != ""
		if ok {
			score += per
			if i < remainder {
				score++
			}
		}
		d := examDetail(q, letter)
		detail = append(detail, d)
	}
	passed := score >= paper.PassScore
	if err := s.Store.SubmitExam(c.Request.Context(), rec.ID, answers, score, passed); err != nil {
		c.JSON(http.StatusConflict, gin.H{"ok": false, "message": "交卷失败，可能已提交"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok": true,
		"result": gin.H{
			"score": score, "total_score": paper.TotalScore, "passed": passed,
			"pass_score": paper.PassScore, "attempt_no": rec.AttemptNo,
			"record_id": rec.ID,
		},
		"detail": detail,
	})
}

// compatLearnRead 记录学习完成。
func (s *Server) compatLearnRead(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	var req struct {
		ID      string `json:"id"`
		Minutes int    `json:"minutes"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "message": "参数不正确"})
		return
	}
	// id 可能是 "art:8" 这类前缀，取数字部分
	idStr := req.ID
	if i := strings.Index(idStr, ":"); i >= 0 {
		idStr = idStr[i+1:]
	}
	itemID, err := strconv.ParseInt(strings.TrimSpace(idStr), 10, 64)
	if err != nil || itemID <= 0 {
		c.JSON(http.StatusOK, gin.H{"ok": true, "recorded": false})
		return
	}
	_ = s.Store.MarkLearnRead(c.Request.Context(), u.ID, itemID, req.Minutes)
	c.JSON(http.StatusOK, gin.H{"ok": true, "recorded": true})
}

// rankQuestions 按主题词给题库排序：命中越多越靠前，本岗位与分类加分，
// 同分按题号，保证同一内容每次抽题结果一致。
func rankQuestions(list []store.CompatQuestion, kw, cat string, myPosts []string, count int) []gin.H {
	words := matchKeywords(kw + " " + cat)
	type scored struct {
		q store.CompatQuestion
		n int
	}
	arr := make([]scored, 0, len(list))
	for _, q := range list {
		text := q.Stem + strings.Join(q.Options, "") + q.Analysis + q.Category
		n := 0
		for _, w := range words {
			if strings.Contains(text, w) {
				n++
			}
		}
		if cat != "" && strings.Contains(text, cat) {
			n += 2
		}
		for _, p := range myPosts {
			if p != "" && q.Job == p {
				n++
			}
		}
		arr = append(arr, scored{q: q, n: n})
	}
	sort.SliceStable(arr, func(i, j int) bool {
		if arr[i].n != arr[j].n {
			return arr[i].n > arr[j].n
		}
		return arr[i].q.ID < arr[j].q.ID
	})
	items := make([]gin.H, 0, count)
	for _, it := range arr {
		if len(items) >= count {
			break
		}
		items = append(items, gin.H{
			"id": it.q.ID, "q": it.q.Stem, "o": it.q.Options, "a": letterIndex(it.q.Answer),
			"e": it.q.Analysis, "c": it.q.Category, "job": it.q.Job,
		})
	}
	return items
}

// compatNoticeQuiz 宣贯配套答题：优先用管理员指定的题目，没指定按宣贯标题主题词排序抽 5 道。
func (s *Server) compatNoticeQuiz(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	id, _ := strconv.ParseInt(c.Query("id"), 10, 64)
	if id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "message": "参数不正确"})
		return
	}
	task, err := s.Store.GetBroadcastTask(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"ok": false, "message": "宣贯不存在"})
		return
	}
	var items []gin.H
	list, err := s.Store.ListCompatQuestionsByIDs(c.Request.Context(), task.QuestionIDs)
	if err == nil && len(list) > 0 {
		items = make([]gin.H, 0, len(list))
		for _, q := range list {
			items = append(items, gin.H{
				"id": q.ID, "q": q.Stem, "o": q.Options, "a": letterIndex(q.Answer),
				"e": q.Analysis, "c": q.Category, "job": q.Job,
			})
		}
	} else {
		all, err2 := s.Store.ListPublishedQuestionsForRanking(c.Request.Context(), 300)
		if err2 != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "题目加载失败"})
			return
		}
		items = rankQuestions(all, task.Title+" "+task.Content, "", postsOf(u), 5)
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "items": items, "title": task.Title})
}

// domainKeywords 是煤矿题库里常见的主题词，用于把知识卡和题目对上。
var domainKeywords = []string{
	"瓦斯", "超限", "顶板", "支护", "冒顶", "片帮", "敲帮问顶", "临时支护",
	"通风", "停风", "局扇", "风量", "机电", "电气", "检修", "停电", "送电", "闭锁",
	"运输", "皮带", "绞车", "提升", "爆破", "火工", "防治水", "透水", "水害",
	"防灭火", "火灾", "粉尘", "职业健康", "规程", "交接班", "隐患", "三违", "应急", "撤离",
}

func matchKeywords(text string) []string {
	out := []string{}
	for _, k := range domainKeywords {
		if strings.Contains(text, k) {
			out = append(out, k)
		}
	}
	return out
}

// compatRelatedQuiz 知识卡「做一组相关的题」：按标题里的主题词匹配题目，
// 同样的知识卡每次抽到的题一致（先按匹配度、再按题号），避免每次都不一样。
func (s *Server) compatRelatedQuiz(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	kw := strings.TrimSpace(c.Query("kw"))
	cat := strings.TrimSpace(c.Query("c"))
	contentID := strings.TrimSpace(c.Query("content"))
	count, _ := strconv.Atoi(c.Query("count"))
	if count <= 0 {
		count = 5
	}
	if count > 10 {
		count = 10
	}
	// 内容手工关联了题目：优先用关联题，不再按关键词猜
	if contentID != "" {
		if linked, err := s.Store.CompatQuestionsByContent(c.Request.Context(), contentID, count); err == nil && len(linked) > 0 {
			items := make([]gin.H, 0, len(linked))
			for _, q := range linked {
				items = append(items, gin.H{
					"id": q.ID, "q": q.Stem, "o": q.Options, "a": letterIndex(q.Answer),
					"e": q.Analysis, "c": q.Category, "job": q.Job,
				})
			}
			c.JSON(http.StatusOK, gin.H{"ok": true, "items": items, "keywords": []string{}, "linked": true})
			return
		}
	}
	list, err := s.Store.ListPublishedQuestionsForRanking(c.Request.Context(), 300)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "题目加载失败"})
		return
	}
	words := matchKeywords(kw + " " + cat)
	myPosts := postsOf(u)
	type scored struct {
		q store.CompatQuestion
		n int
	}
	arr := make([]scored, 0, len(list))
	for _, q := range list {
		text := q.Stem + strings.Join(q.Options, "") + q.Analysis + q.Category
		n := 0
		for _, w := range words {
			if strings.Contains(text, w) {
				n++
			}
		}
		if cat != "" && strings.Contains(text, cat) {
			n += 2
		}
		for _, p := range myPosts {
			if p != "" && q.Job == p {
				n++
			}
		}
		arr = append(arr, scored{q: q, n: n})
	}
	sort.SliceStable(arr, func(i, j int) bool {
		if arr[i].n != arr[j].n {
			return arr[i].n > arr[j].n
		}
		return arr[i].q.ID < arr[j].q.ID
	})
	items := make([]gin.H, 0, count)
	for _, it := range arr {
		if len(items) >= count {
			break
		}
		items = append(items, gin.H{
			"id": it.q.ID, "q": it.q.Stem, "o": it.q.Options, "a": letterIndex(it.q.Answer),
			"e": it.q.Analysis, "c": it.q.Category, "job": it.q.Job,
		})
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "items": items, "keywords": words})
}

// compatLearnItemQuiz 学习条目小测：优先用条目关联的题目；
// 没有关联题时按条目标题/分类做相关排序（与网页端一致）。
func (s *Server) compatLearnItemQuiz(c *gin.Context) {
	u := s.compatCurrentUser(c)
	if u == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"ok": false, "message": "请先登录"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "message": "参数不正确"})
		return
	}
	count, _ := strconv.Atoi(c.Query("count"))
	if count <= 0 {
		count = 5
	}
	if count > 10 {
		count = 10
	}
	item, err := s.Store.GetLearnItem(c.Request.Context(), id)
	if err != nil || item.Status != "published" {
		c.JSON(http.StatusNotFound, gin.H{"ok": false, "message": "学习条目不存在"})
		return
	}
	list, err := s.Store.ListCompatQuestionsByItemID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "题目加载失败"})
		return
	}
	var items []gin.H
	if len(list) > 0 {
		items = make([]gin.H, 0, len(list))
		for i, q := range list {
			if i >= count {
				break
			}
			items = append(items, gin.H{
				"id": q.ID, "q": q.Stem, "o": q.Options, "a": letterIndex(q.Answer),
				"e": q.Analysis, "c": q.Category, "job": q.Job,
			})
		}
	} else {
		all, err2 := s.Store.ListPublishedQuestionsForRanking(c.Request.Context(), 300)
		if err2 != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"ok": false, "message": "题目加载失败"})
			return
		}
		items = rankQuestions(all, item.Title+" "+item.Category, item.Category, postsOf(u), count)
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "items": items})
}
