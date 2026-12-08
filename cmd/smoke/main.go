// smoke 是端到端自测程序：按验收判据跑一遍 S1–S7 的主链路。
//
//	go run ./cmd/smoke -base http://127.0.0.1:8080 -doc testdata/煤矿安全规程节选.docx
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	baseURL  = flag.String("base", "http://127.0.0.1:8080", "服务地址")
	docPath  = flag.String("doc", "testdata/煤矿安全规程节选.docx", "待入库的规程文档")
	failures int
	passed   int
	started  = time.Now()
)

func main() {
	flag.Parse()

	section("S1 健康检查")
	health := mustGet("/healthz", "")
	check(health["status"] == "ok", "healthz 返回 ok")
	checks, _ := health["checks"].(map[string]any)
	check(sub(checks, "db", "status") == "up", "db 状态 up")
	check(sub(checks, "llm", "status") == "up", "llm 状态 up")
	check(checks["tunnel"] != nil, "tunnel 状态存在")

	section("S2 登录与 RBAC")
	admin := login("admin", "Admin@123456")
	leader := login("leader01", "Leader@123456")
	worker := login("worker01", "Worker@123456")
	check(admin.token != "" && leader.token != "" && worker.token != "", "三类账号均可登录")

	code, _ := worker.call("GET", "/api/v1/users", nil)
	check(code == http.StatusForbidden, "员工访问用户管理返回 403")
	code, adminUsers := admin.call("GET", "/api/v1/users?page_size=50", nil)
	check(code == http.StatusOK, "管理员访问用户管理返回 200")
	check(len(asList(adminUsers)) >= 7, "初始化账号可见")

	// 自测专用账号：用它的口令错误来做锁定用例，避免污染真实账号。
	_, depts := admin.call("GET", "/api/v1/depts", nil)
	deptID := 2
	if l := asList(depts); len(l) > 0 {
		deptID = int(num(l[0].(map[string]any)["id"]))
	}
	code, probe := admin.call("POST", "/api/v1/users", map[string]any{
		"username": "smokeprobe", "password": "Probe@123456", "name": "自测账号",
		"role": "employee", "dept_id": deptID,
	})
	if code == http.StatusConflict {
		check(true, "自测账号已存在，复用")
	} else {
		check(code == http.StatusOK && num(probe["id"]) > 0, "创建自测账号")
	}
	probeID := int64(num(probe["id"]))
	if probeID == 0 {
		_, listed := admin.call("GET", "/api/v1/users?keyword=smokeprobe", nil)
		if l := asList(listed); len(l) > 0 {
			probeID = int64(num(l[0].(map[string]any)["id"]))
		}
	}

	// 单次输错不能锁定：先错一次，再用正确口令必须能登录。
	bad := loginCode("smokeprobe", "wrong-password")
	check(bad == http.StatusUnauthorized, "单次错误口令被拒绝")
	afterOne := loginCode("smokeprobe", "Probe@123456")
	check(afterOne == http.StatusOK, "单次输错后正确口令仍可登录（未被误锁）")

	// 连续错到阈值才锁定，管理员可解锁。
	var lockedCode int
	for i := 0; i < 6; i++ {
		lockedCode = loginCode("smokeprobe", "wrong-password")
		if lockedCode == http.StatusLocked {
			break
		}
	}
	check(lockedCode == http.StatusLocked, "连续错误达到阈值后锁定")
	code, _ = admin.call("POST", fmt.Sprintf("/api/v1/users/%d/unlock", probeID), nil)
	check(code == http.StatusOK, "锁定账号可解锁")
	check(loginCode("smokeprobe", "Probe@123456") == http.StatusOK, "解锁后可正常登录")
	section("小程序登录")
	wxCode := fmt.Sprintf("smoke-wx-%d", time.Now().UnixNano())
	_, wl := admin.call("POST", "/api/v1/auth/wx-login", map[string]any{"code": wxCode})
	check(wl["need_bind"] == true, "新 openid 返回绑定票据")
	bindTicket := str(wl["bind_ticket"])
	code, wb := admin.call("POST", "/api/v1/auth/wx-bind", map[string]any{
		"bind_ticket": bindTicket, "username": "worker01", "password": "Worker@123456",
	})
	check(code == http.StatusOK && str(wb["token"]) != "", "首次绑定工号后直接发会话")
	loginTicket := str(wb["ticket"])
	check(loginTicket != "", "绑定后返回一次性登录票据")
	code, tl := admin.call("POST", "/api/v1/auth/ticket", map[string]any{"code": loginTicket})
	check(code == http.StatusOK && str(tl["token"]) != "", "票据可换会话")
	code, _ = admin.call("POST", "/api/v1/auth/ticket", map[string]any{"code": loginTicket})
	check(code == http.StatusUnauthorized, "票据只能使用一次")
	_, wl2 := admin.call("POST", "/api/v1/auth/wx-login", map[string]any{"code": wxCode})
	check(wl2["need_bind"] != true && str(wl2["token"]) != "", "已绑定 openid 免密登录")

	_, me := worker.call("GET", "/api/v1/auth/me", nil)
	check(me["user"] != nil, "员工可读取自身信息")

	section("S3 文档上传、解析与发布")
	docID := uploadDoc(admin, *docPath, map[string]string{"category": "规程", "force": "true"}).ID
	check(docID > 0, fmt.Sprintf("上传文档成功 id=%d", docID))
	waitDoc(docID, admin, "pending_review", 90*time.Second)

	_, chunkPage := admin.call("GET", fmt.Sprintf("/api/v1/docs/%d/chunks", docID), nil)
	chunks := asList(chunkPage)
	check(len(chunks) >= 15, fmt.Sprintf("切分出 %d 个条款切片", len(chunks)))
	clauses := map[string]bool{}
	for _, c := range chunks {
		if s := str(c.(map[string]any)["clause_no"]); s != "" {
			clauses[s] = true
		}
	}
	check(len(clauses) >= 15, fmt.Sprintf("识别到 %d 个不同条款号", len(clauses)))
	check(clauses["第一百三十六条"] && clauses["第四百四十二条"], "关键条款号切分正确")

	code, _ = worker.call("POST", fmt.Sprintf("/api/v1/docs/%d/publish", docID), nil)
	check(code == http.StatusForbidden, "员工无权发布文档")

	code, _ = admin.call("POST", fmt.Sprintf("/api/v1/docs/%d/publish", docID), nil)
	check(code == http.StatusOK, "管理员发布文档成功")
	waitDoc(docID, admin, "published", 30*time.Second)

	code, _ = admin.call("POST", fmt.Sprintf("/api/v1/docs/%d/publish", docID), nil)
	check(code == http.StatusConflict, "重复发布返回 409")

	chunkID := int64(0)
	if len(chunks) > 0 {
		chunkID = int64(num(chunks[0].(map[string]any)["id"]))
	}
	// 上传去重：同一份内容再次上传应复用原文档，force 才重新入库
	section("S3 上传去重")
	dup := uploadDoc(admin, *docPath, map[string]string{"category": "规程"})
	check(dup.ID == docID && dup.Duplicate, fmt.Sprintf("相同内容重复上传复用原文档（doc=%d dup=%d duplicate=%v）", docID, dup.ID, dup.Duplicate))
	forced := uploadDoc(admin, *docPath, map[string]string{"category": "规程", "force": "true"})
	check(forced.ID != docID && !forced.Duplicate, "force=true 可强制重新入库")
	if forced.ID > 0 {
		_, _ = admin.call("DELETE", fmt.Sprintf("/api/v1/docs/%d", forced.ID), nil)
	}
	text := mustText(fmt.Sprintf("/api/v1/chunks/%d/text", chunkID), worker.token)
	check(chunkID > 0 && strings.Contains(text, "第"), "切片原文可直接打开")

	// 非条文类文档（制度、操作规程、事故案例）：按段落切分入库，不再整体拒收
	// 建设方案七（二）：这几类文档也要能进知识库。
	section("S3 非条文文档按段落切分")
	freeDoc := []byte("某某煤矿安全管理制度\n一、入井管理\n所有入井人员必须佩戴安全帽、矿灯和自救器，入井前接受检身。\n二、交接班管理\n交接班必须现场进行，交清设备运行、隐患处理和注意事项。")
	code, freeBody := uploadBytes("/api/v1/docs", "安全管理制度.txt", admin.token, freeDoc)
	freeID := int64(0)
	if code == http.StatusOK {
		freeID = uploadedDocID(freeBody)
	}
	check(freeID > 0, "上传无条款结构的制度文档")
	if freeID > 0 {
		waitDoc(freeID, admin, "pending_review", 60*time.Second)
		_, freeChunks := admin.call("GET", fmt.Sprintf("/api/v1/docs/%d/chunks", freeID), nil)
		fl := asList(freeChunks)
		check(len(fl) >= 2, fmt.Sprintf("按段落切出 %d 个切片", len(fl)))
		fakeClause := 0
		for _, c := range fl {
			if s := str(c.(map[string]any)["clause_no"]); s != "" {
				fakeClause++
			}
		}
		check(fakeClause == 0, "段落切片不编造条款号")
		_, _ = admin.call("DELETE", fmt.Sprintf("/api/v1/docs/%d", freeID), nil)
	}

	// FAQ 导入：CSV 一问一答，一条一片
	section("S3 FAQ 导入")
	faqCSV := []byte("\ufeff问题,答案\n瓦斯超限怎么办？,立即停电撤人并汇报调度。\n停风了怎么办？,立即撤人、断电、设栅栏。\n")
	code, faqBody := uploadBytes("/api/v1/docs", "高频问题.csv", admin.token, faqCSV)
	faqID := int64(0)
	if code == http.StatusOK {
		faqID = uploadedDocID(faqBody)
	}
	check(faqID > 0, "上传 FAQ 文档")
	if faqID > 0 {
		waitDoc(faqID, admin, "pending_review", 60*time.Second)
		_, faqChunks := admin.call("GET", fmt.Sprintf("/api/v1/docs/%d/chunks", faqID), nil)
		ql := asList(faqChunks)
		check(len(ql) == 2, fmt.Sprintf("FAQ 切出 %d 个问答切片", len(ql)))
		if len(ql) > 0 {
			check(str(ql[0].(map[string]any)["clause_no"]) == "FAQ-1", "FAQ 条款号按问答编号")
		}
		_, _ = admin.call("DELETE", fmt.Sprintf("/api/v1/docs/%d", faqID), nil)
	}

	// 真正没有可切分内容的文档仍然失败，且不留脏切片
	section("S3 解析失败不写脏数据")
	badDoc := []byte("   \n\n \n")
	code, badBody := uploadBytes("/api/v1/docs", "空白文档.txt", admin.token, badDoc)
	badID := int64(0)
	if code == http.StatusOK {
		badID = uploadedDocID(badBody)
	}
	check(badID > 0, "上传空内容文档")
	if badID > 0 {
		status := ""
		for i := 0; i < 60; i++ {
			_, d := admin.call("GET", fmt.Sprintf("/api/v1/docs/%d", badID), nil)
			status = str(d["status"])
			if status == "failed" {
				break
			}
			time.Sleep(time.Second)
		}
		check(status == "failed", "空内容文档解析失败")
		_, badChunks := admin.call("GET", fmt.Sprintf("/api/v1/docs/%d/chunks", badID), nil)
		check(len(asList(badChunks)) == 0, "解析失败不留切片")
		_, _ = admin.call("DELETE", fmt.Sprintf("/api/v1/docs/%d", badID), nil)
	}

	// 版本历史：发布即生成快照，可回滚，可对比
	_, verRes := admin.call("GET", fmt.Sprintf("/api/v1/docs/%d/versions", docID), nil)
	verList := asList(verRes)
	check(len(verList) >= 1, fmt.Sprintf("发布生成版本快照（%d 个）", len(verList)))
	if len(verList) > 0 {
		ver := int(num(verList[0].(map[string]any)["version"]))
		code, rolled := admin.call("POST",
			fmt.Sprintf("/api/v1/docs/%d/versions/%d/rollback", docID, ver), nil)
		check(code == http.StatusOK && int(num(rolled["version"])) > ver, "回滚生成新版本")
		newVer := int(num(rolled["version"]))
		_, diffRes := admin.call("GET",
			fmt.Sprintf("/api/v1/docs/%d/diff?from=%d&to=%d", docID, ver, newVer), nil)
		check(len(asList(map[string]any{"list": diffRes["added"]})) == 0 &&
			len(asList(map[string]any{"list": diffRes["removed"]})) == 0,
			"同版本回滚无条款差异")
	}

	section("S4 向量检索")
	var top map[string]any
	for i := 0; i < 60; i++ {
		code, res := leader.call("POST", "/api/v1/qa/search", map[string]any{
			"question": "瓦斯浓度达到1.5%时怎么办？", "top_k": 6,
		})
		if code == http.StatusOK && len(asList(res)) > 0 {
			cand := asList(res)[0].(map[string]any)
			// 嵌入还没就绪时只有词法命中，score 为 0；等到有向量分数再断言
			if num(cand["score"]) > 0 {
				top = cand
				break
			}
		}
		time.Sleep(time.Second)
	}
	check(top != nil, "向量索引已就绪")
	if top != nil {
		check(str(top["clause_no"]) == "第一百三十六条", "检索首位命中第一百三十六条")
		check(num(top["score"]) > 0, "返回相似度分数")
	}

	section("S5 问答与引用校验")
	code, ans := worker.call("POST", "/api/v1/qa/ask", map[string]any{
		"question": "瓦斯浓度达到1.5%时应当怎么处理？",
	})
	check(code == http.StatusOK && ans["answered"] == true, "可回答问题被回答")
	cites := asList(map[string]any{"list": ans["citations"]})
	check(len(cites) > 0, "回答带引用")
	if len(cites) > 0 {
		c := cites[0].(map[string]any)
		check(str(c["clause_no"]) == "第一百三十六条", "引用条款号正确")
		body := mustText(fmt.Sprintf("/api/v1/chunks/%d/text", int64(num(c["chunk_id"]))), worker.token)
		check(strings.Contains(body, "1.5%"), "引用原文可打开且内容一致")
	}
	check(strings.Contains(str(ans["answer"]), "第一百三十六条"), "答案正文包含条款号")

	acts := asList(map[string]any{"list": ans["actions"]})
	check(len(acts) >= 2, fmt.Sprintf("处置动作逐条拆分（%d 条）", len(acts)))
	if len(acts) > 0 {
		joined := ""
		for _, a := range acts {
			joined += str(a)
		}
		check(strings.Contains(joined, "切断电源"), "动作内容来自条文原文")
		check(!strings.Contains(str(ans["answer"]), "1. "), "编号动作不再留在正文里")
	}

	_, fb := worker.call("POST", "/api/v1/qa/ask", map[string]any{
		"question": "综采工作面采煤机滚筒截齿的更换周期是多少天？",
	})
	check(fb["answered"] == false, "无依据问题走兜底")
	check(strings.Contains(str(fb["answer"]), "未找到明确依据"), "兜底话术正确")

	_, logs := admin.call("GET", "/api/v1/qa/logs?page_size=50", nil)
	check(len(asList(logs)) >= 2, fmt.Sprintf("问答留痕 %d 条", len(asList(logs))))

	// 建设方案第一批：安全文化内容运营、宣贯解读要点、培训员角色、风险点案例
	section("建设方案第一批：内容/宣贯/角色")
	code, made := admin.call("POST", "/api/v1/content", map[string]any{
		"kind": "culture", "cat": "寄语", "title": "自测寄语",
		"body": "第一段内容。\n第二段内容。", "status": "draft",
	})
	check(code == http.StatusOK, "后台可新建内容草稿")
	contentID := str(made["id"])
	if contentID != "" {
		code, _ = admin.call("POST", "/api/v1/content", map[string]any{
			"id": contentID, "kind": "culture", "cat": "寄语", "title": "自测寄语",
			"body": "第一段内容。", "status": "published",
		})
		check(code == http.StatusOK, "内容可发布")
		_, cult := worker.call("GET", "/api/v1/culture?kind=culture", nil)
		visible := false
		for _, it := range asList(map[string]any{"list": cult["items"]}) {
			if str(it.(map[string]any)["id"]) == contentID {
				visible = true
			}
		}
		check(visible, "发布后的内容员工端可见")
		_, detail := worker.call("GET", "/api/v1/culture/"+contentID, nil)
		check(detail["item"] != nil, "员工端可打开内容详情")
		code, _ = worker.call("POST", "/api/v1/content", map[string]any{
			"kind": "culture", "title": "员工越权", "body": "x",
		})
		check(code == http.StatusForbidden, "员工无权管理内容")
		code, _ = admin.call("DELETE", "/api/v1/content/"+contentID, nil)
		check(code == http.StatusOK, "内容可删除")
	}

	code, draft := admin.call("POST", "/api/v1/broadcast/draft", map[string]any{
		"title":   "新版规程宣贯",
		"content": "入井必须佩戴安全帽。严禁酒后入井。瓦斯超限必须停电撤人。",
	})
	draftPts := asList(map[string]any{"list": draft["points"]})
	check(code == http.StatusOK && len(draftPts) >= 2,
		fmt.Sprintf("宣贯解读要点自动生成（%d 条）", len(draftPts)))

	code, _ = admin.call("POST", "/api/v1/users", map[string]any{
		"username": "smoketrainer", "password": "Trainer@123456", "name": "培训员自测",
		"role": "trainer", "dept_id": deptID,
	})
	check(code == http.StatusOK || code == http.StatusConflict, "培训员角色可创建")
	trSess := login("smoketrainer", "Trainer@123456")
	code, _ = trSess.call("GET", "/api/v1/training/plans", nil)
	check(code == http.StatusOK, "培训员可访问带培计划")

	// 师傅月度小结 + 一人一档导出
	_, meAdmin := admin.call("GET", "/api/v1/auth/me", nil)
	adminID := int64(0)
	if u, ok := meAdmin["user"].(map[string]any); ok {
		adminID = int64(num(u["id"]))
	}
	_, us := admin.call("GET", "/api/v1/users?keyword=worker01", nil)
	workerID := int64(0)
	if l := asList(map[string]any{"list": us["list"]}); len(l) > 0 {
		workerID = int64(num(l[0].(map[string]any)["id"]))
	}
	var plan map[string]any
	if workerID > 0 && adminID > 0 {
		code, plan = admin.call("POST", "/api/v1/training/plans", map[string]any{
			"user_id": workerID, "mentor_user_id": adminID, "title": "自测带培计划", "total_weeks": 4,
		})
		check(code == http.StatusOK, "创建带培计划（用于小结）")
	}
	if pid := int64(num(plan["id"])); pid > 0 {
		code, note := trSess.call("POST", fmt.Sprintf("/api/v1/training/plans/%d/notes", pid), map[string]any{
			"kind": "monthly", "period": "2026-11",
			"content": "本月跟班正常，已掌握敲帮问顶与支护检查，下月重点独立上岗考核。",
		})
		check(code == http.StatusOK && num(note["id"]) > 0, "培训员可写师傅月度小结")
		_, nl := trSess.call("GET", fmt.Sprintf("/api/v1/training/plans/%d/notes", pid), nil)
		check(len(asList(map[string]any{"list": nl["list"]})) == 1, "小结按计划可查")
		code, _ = worker.call("POST", fmt.Sprintf("/api/v1/training/plans/%d/notes", pid), map[string]any{
			"content": "员工不该能写师傅小结，这里故意提交一条超长内容验证越权。",
		})
		check(code == http.StatusForbidden, "员工不能写师傅小结")
	}
	if workerID > 0 {
		code, body := trSess.raw("GET", fmt.Sprintf("/api/v1/export/training-archive?user_id=%d", workerID))
		check(code == http.StatusOK && strings.HasPrefix(body, "PK"), "培训员可导出培训档案（xlsx）")
		code, _ = worker.raw("GET", fmt.Sprintf("/api/v1/export/training-archive?user_id=%d", workerID))
		check(code == http.StatusForbidden, "员工不能导出培训档案")
	}

	// 小程序端：计划里带 canWrite / notes；师傅可写、徒弟 403
	if pid := int64(num(plan["id"])); pid > 0 && workerID > 0 {
		tr := mustGet("/api/training", worker.token)
		plans := asList(map[string]any{"list": tr["plans"]})
		check(len(plans) == 1, "小程序带培计划返回")
		if len(plans) == 1 {
			m := plans[0].(map[string]any)
			check(m["canWrite"] == false, "小程序：徒弟只能看不能写")
			check(len(asList(map[string]any{"list": m["notes"]})) >= 1, "小程序：能读到师傅小结")
		}
		code, _ = admin.call("POST", "/api/training/note", map[string]any{
			"plan_id": pid, "kind": "final", "period": "2026-11",
			"content": "期满总结：已通过岗位安全考试，具备独立上岗条件。",
		})
		check(code == http.StatusOK, "小程序接口可写期满总结")
		code, _ = worker.call("POST", "/api/training/note", map[string]any{
			"plan_id": pid, "content": "徒弟不该能写小结，这里故意提交一条超长内容验证越权。",
		})
		check(code == http.StatusForbidden, "小程序接口拦截徒弟写小结")

		// 师傅身份：管理员是这份计划的师傅，/api/training 也要能看到带的人
		mt := mustGet("/api/training", admin.token)
		mplans := asList(map[string]any{"list": mt["plans"]})
		mentorSees := false
		for _, it := range mplans {
			if m, ok := it.(map[string]any); ok && m["asMentor"] == true && int64(num(m["id"])) == pid {
				mentorSees = true
			}
		}
		check(mentorSees, "师傅能在小程序看到自己带的学员计划")

		// 师傅在小程序确认阶段
		_, det := admin.call("GET", fmt.Sprintf("/api/v1/training/plans/%d", pid), nil)
		stages := asList(map[string]any{"list": det["stages"]})
		if len(stages) > 0 {
			sid := int64(num(stages[0].(map[string]any)["id"]))
			code, _ = admin.call("POST", "/api/training/stage", map[string]any{"stage_id": sid, "done": true})
			check(code == http.StatusOK, "师傅可在小程序确认阶段")
			tr2 := mustGet("/api/training", worker.token)
			plans2 := asList(map[string]any{"list": tr2["plans"]})
			doneSeen := false
			if len(plans2) > 0 {
				if m2, ok := plans2[0].(map[string]any); ok {
					for _, st := range asList(map[string]any{"list": m2["stages"]}) {
						if sm, ok := st.(map[string]any); ok && int64(num(sm["id"])) == sid && sm["done"] == true {
							doneSeen = true
						}
					}
				}
			}
			check(doneSeen, "徒弟能看到阶段已完成")
			code, _ = worker.call("POST", "/api/training/stage", map[string]any{"stage_id": sid, "done": true})
			check(code == http.StatusForbidden, "徒弟不能确认阶段")
		}
	}

	// 兼容层统一鉴权：匿名不能拿题库/统计，健康检查仍公开
	code, _ = callRaw("GET", "/api/questions?count=1", "", nil)
	check(code == http.StatusUnauthorized, "匿名访问兼容层被拒")
	code, _ = callRaw("GET", "/api/health", "", nil)
	check(code == http.StatusOK, "健康检查匿名可访问")

	// 管理动作不能被普通员工调用（write(self) 只用于参加考试/提交进度/签收）
	code, _ = worker.call("POST", "/api/v1/exam/papers", map[string]any{
		"title": "员工越权建卷", "question_ids": []int64{1}})
	check(code == http.StatusForbidden, "员工不能新建试卷")
	code, _ = worker.call("POST", "/api/v1/learn/items", map[string]any{
		"title": "员工越权建学习条目", "content": "x"})
	check(code == http.StatusForbidden, "员工不能新建学习条目")
	code, _ = worker.call("POST", "/api/v1/broadcast/tasks", map[string]any{
		"title": "员工越权发宣贯", "content": "x"})
	check(code == http.StatusForbidden, "员工不能发布宣贯")

	// 隐患辨识训练：建题 → 本岗位可见 → 员工列表不泄漏答案 → 作答判分 → 小程序进度
	drillImg := "/uploads/demo.jpg"
	_, upImg := callRaw("POST", "/api/upload", admin.token, map[string]any{
		"data": "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAYAAABytg0kAAAAFElEQVR42mP8z8BQz0AEYBxVSFUAANXfBfkGq9WQAAAAAElFTkSuQmCC",
	})
	if u, ok := upImg["url"].(string); ok && u != "" {
		drillImg = u
	}
	code, dres := admin.call("POST", "/api/v1/drills", map[string]any{
		"title": "自测-端头支护辨识", "image_url": drillImg,
		"options": []string{"没有隐患", "棚梁未架、空顶作业", "支护完好"}, "answer": 1,
		"analysis": "端头空顶必须架棚。", "post": "采煤机司机", "level": "high", "status": "published",
	})
	drillID := int64(num(dres["id"]))
	check(code == http.StatusOK && drillID > 0, "可创建隐患辨识题")
	if drillID > 0 {
		code, dl := worker.call("GET", "/api/v1/drills?page_size=50", nil)
		found, leaked := false, false
		for _, it := range asList(dl) {
			if m, ok := it.(map[string]any); ok && int64(num(m["id"])) == drillID {
				found = true
				if int64(num(m["answer"])) >= 0 || str(m["analysis"]) != "" {
					leaked = true
				}
			}
		}
		check(code == http.StatusOK && found, "本岗位能看到辨识题")
		check(!leaked, "员工列表不泄漏答案与解析")
		code, ans := worker.call("POST", fmt.Sprintf("/api/v1/drills/%d/answer", drillID), map[string]any{"choice": 1})
		check(code == http.StatusOK && ans["correct"] == true, "辨识题答对判分正确")
		code, ans = worker.call("POST", fmt.Sprintf("/api/v1/drills/%d/answer", drillID), map[string]any{"choice": 0})
		check(code == http.StatusOK && ans["correct"] == false, "辨识题答错判分正确")
		code, cl := worker.raw("GET", "/api/drills")
		check(code == http.StatusOK && strings.Contains(cl, "自测-端头支护辨识"), "小程序辨识列表返回题目")
	}

	// 试卷按岗位发放：本岗位能开考，别的岗位 403，列表也不出现
	qb := mustGet("/api/questions?all=1&count=3", admin.token)
	qids := []any{}
	for _, it := range asList(map[string]any{"list": qb["items"]}) {
		if m, ok := it.(map[string]any); ok {
			qids = append(qids, m["id"])
		}
	}
	if len(qids) >= 1 {
		code, mine := admin.call("POST", "/api/v1/exam/papers", map[string]any{
			"title": "岗位卷-采煤机司机", "question_ids": qids[:1], "job": "采煤机司机",
			"status": "published", "pass_score": 60, "duration_min": 30, "max_attempts": 1,
		})
		myPid := int64(num(mine["id"]))
		check(code == http.StatusOK && myPid > 0, "可创建按岗位发放的试卷")
		if myPid > 0 {
			code, _ = worker.call("POST", fmt.Sprintf("/api/v1/exam/papers/%d/start", myPid), nil)
			check(code == http.StatusOK, "本岗位可开始岗位卷")
		}
		code, other := admin.call("POST", "/api/v1/exam/papers", map[string]any{
			"title": "岗位卷-电工", "question_ids": qids[:1], "job": "电工",
			"status": "published", "pass_score": 60, "duration_min": 30, "max_attempts": 1,
		})
		otherPid := int64(num(other["id"]))
		if code == http.StatusOK && otherPid > 0 {
			code, body := worker.raw("POST", fmt.Sprintf("/api/v1/exam/papers/%d/start", otherPid))
			check(code == http.StatusForbidden, "其他岗位不能开始")
			_ = body
			cl := mustGet("/api/exams", worker.token)
			found := false
			for _, it := range asList(map[string]any{"list": cl["items"]}) {
				if m, ok := it.(map[string]any); ok && int64(num(m["id"])) == otherPid {
					found = true
				}
			}
			check(!found, "其他岗位的试卷不出现在列表")
		}
	}

	// 兼任岗位：给员工加「电工」，应能收到电工卷
	if len(qids) >= 1 {
		_, meInfo2 := worker.call("GET", "/api/v1/auth/me", nil)
		wUser := meInfo2["user"].(map[string]any)
		wid := int64(num(wUser["id"]))
		base := map[string]any{
			"name": str(wUser["name"]), "post": str(wUser["post"]), "role": str(wUser["role"]),
			"status": "active", "dept_id": wUser["dept_id"], "phone": str(wUser["phone"]),
			"extra_posts": []string{"电工"},
		}
		code, _ = admin.call("PUT", fmt.Sprintf("/api/v1/users/%d", wid), base)
		check(code == http.StatusOK, "可给员工加兼任岗位")
		code, other2 := admin.call("POST", "/api/v1/exam/papers", map[string]any{
			"title": "兼任岗位自检-电工卷", "question_ids": qids[:1], "job": "电工",
			"status": "published", "pass_score": 60, "duration_min": 30, "max_attempts": 1,
		})
		opid := int64(num(other2["id"]))
		if code == http.StatusOK && opid > 0 {
			cl2 := mustGet("/api/exams", worker.token)
			seen := false
			items2, _ := cl2["items"].([]any)
			for _, it := range items2 {
				if m, ok := it.(map[string]any); ok && int64(num(m["id"])) == opid {
					seen = true
				}
			}
			check(seen, fmt.Sprintf("兼任岗位能看到对应岗位卷（%d 条，找 %d）", len(items2), opid))
			code, _ = worker.call("POST", fmt.Sprintf("/api/v1/exam/papers/%d/start", opid), nil)
			check(code == http.StatusOK, "兼任岗位可直接开考")
		}
		base["extra_posts"] = []string{}
		_, _ = admin.call("PUT", fmt.Sprintf("/api/v1/users/%d", wid), base)
	}

	// 带图问答：上传图片 + 一句描述，接口必须能返回结果（OCR 可能为空，不应报错）
	pngB64 := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+ip1sAAAAASUVORK5CYII="
	code, up := callRaw("POST", "/api/upload", worker.token, map[string]any{"data": "data:image/png;base64," + pngB64})
	check(code == http.StatusOK && up["url"] != "", "图片上传可用于问答")
	if imgURL, _ := up["url"].(string); imgURL != "" {
		code, ca := callRaw("POST", "/api/chat", worker.token, map[string]any{
			"question": "这张图片里是什么，需要怎么处理？", "image": imgURL,
		})
		check(code == http.StatusOK && ca["ok"] == true, "带图问答可返回结果")
	}

	// 问答转人工：员工提交 → 安全科看到 → 回复 → 员工消息里能收到
	code, tr := callRaw("POST", "/api/qa/transfer", worker.token, map[string]any{
		"question": "瓦斯超限除了停电撤人还有哪些要求？",
		"answer":   "停止工作、切断电源、撤出人员",
	})
	tid := int64(num(tr["id"]))
	check(code == http.StatusOK && tid > 0, "员工可提交问答转人工")
	if tid > 0 {
		code, tl := admin.call("GET", "/api/v1/qa/tickets?status=pending", nil)
		check(code == http.StatusOK && len(asList(map[string]any{"list": tl["list"]})) >= 1, "安全科能看到待回复工单")
		code, _ = worker.call("POST", fmt.Sprintf("/api/v1/qa/tickets/%d/reply", tid), map[string]any{
			"reply": "员工不该能回复工单，这里是越权测试内容。",
		})
		check(code == http.StatusForbidden, "员工不能回复转人工工单")
		code, _ = admin.call("POST", fmt.Sprintf("/api/v1/qa/tickets/%d/reply", tid), map[string]any{
			"reply": "依据《煤矿安全规程》第一百三十六条，必须停止工作、切断电源、撤出人员并报告矿调度室。",
		})
		check(code == http.StatusOK, "安全科可回复转人工")
		msg := mustGet("/api/messages?kind=qa", worker.token)
		check(len(asList(map[string]any{"list": msg["items"]})) >= 1, "员工在消息中心收到问答回复")
	}

	// 成绩回看：选项、正确答案、解析都要能拿到
	recs := mustGet("/api/exam/records", worker.token)
	if rl := asList(map[string]any{"list": recs["items"]}); len(rl) > 0 {
		rid := int64(num(rl[0].(map[string]any)["id"]))
		rv := mustGet(fmt.Sprintf("/api/exam/records/%d", rid), worker.token)
		okDetail := false
		if det := asList(map[string]any{"list": rv["detail"]}); len(det) > 0 {
			if d0, ok := det[0].(map[string]any); ok {
				opts := asList(map[string]any{"list": d0["o"]})
				okDetail = len(opts) >= 2 && d0["e"] != "" && d0["right"] != ""
			}
		}
		check(okDetail, "成绩回看含选项、正确答案与解析")
	}

	// 删除计划：管理员可删、培训员不可删
	if workerID > 0 && adminID > 0 {
		var delPlan map[string]any
		code, delPlan = admin.call("POST", "/api/v1/training/plans", map[string]any{
			"user_id": workerID, "mentor_user_id": adminID, "title": "待删除自测计划", "total_weeks": 2,
		})
		if did := int64(num(delPlan["id"])); did > 0 {
			code, _ = trSess.raw("DELETE", fmt.Sprintf("/api/v1/training/plans/%d", did))
			check(code == http.StatusForbidden, "培训员不能删除带培计划")
			code, _ = admin.raw("DELETE", fmt.Sprintf("/api/v1/training/plans/%d", did))
			check(code == http.StatusOK, "管理员可删除带培计划")
			code, _ = admin.call("GET", fmt.Sprintf("/api/v1/training/plans/%d", did), nil)
			check(code == http.StatusNotFound, "删除后计划不存在")
		}
	}

	code, rk := admin.call("POST", "/api/v1/risks", map[string]any{
		"post": "通用", "category": "自测", "title": "案例字段自测", "level": "中",
		"measures": []string{"措施一"}, "case_text": "某矿案例：未按规定支护。",
	})
	check(code == http.StatusOK, "风险点可写典型案例")
	if rid := int64(num(rk["id"])); rid > 0 {
		_, rlist := admin.call("GET", "/api/v1/risks", nil)
		foundCase := false
		for _, it := range asList(rlist) {
			m := it.(map[string]any)
			if int64(num(m["id"])) == rid && strings.Contains(str(m["case_text"]), "未按规定支护") {
				foundCase = true
			}
		}
		check(foundCase, "典型案例随风险点返回")
		_, _ = admin.call("DELETE", fmt.Sprintf("/api/v1/risks/%d", rid), nil)
	}

	section("S4/S5 方案评测集")
	runRetrievalEval(admin, "testdata/eval/retrieval_20.json", 20, 0.85)
	runQAEval(admin, "testdata/eval/qa_30.json", 30, 0.9)

	section("S6 学习、小测、宣贯、考试")
	_, items := worker.call("GET", "/api/v1/learn/items", nil)
	itemList := asList(items)
	// 学习清单按岗位过滤：员工只看到「通用 + 本岗位」，不再是全矿全量
	check(len(itemList) >= 1, fmt.Sprintf("学习条目 %d 条（岗位过滤后）", len(itemList)))
	if len(itemList) > 0 {
		// 选一条带小测题的条目（历史/自检数据里可能有没有题的条目）
		itemID := int64(0)
		for _, it := range itemList {
			cand := int64(num(it.(map[string]any)["id"]))
			if cand <= 0 {
				continue
			}
			_, qq := worker.call("GET", fmt.Sprintf("/api/v1/quiz/items/%d/questions", cand), nil)
			if itemID == 0 {
				itemID = cand
			}
			if len(asList(qq)) > 0 {
				itemID = cand
				break
			}
		}
		code, rec := worker.call("POST", fmt.Sprintf("/api/v1/learn/items/%d/progress", itemID),
			map[string]any{"progress": 100, "duration_sec": 300})
		check(code == http.StatusOK && rec["status"] == "completed", "学习进度完成")

		_, qs := worker.call("GET", fmt.Sprintf("/api/v1/quiz/items/%d/questions", itemID), nil)
		qlist := asList(qs)
		check(len(qlist) >= 1, "小测题目可获取")
		if len(qlist) >= 1 {
			check(str(qlist[0].(map[string]any)["answer"]) == "", "员工端题目不含答案")
			answers := map[string]string{}
			for _, q := range qlist {
				answers[fmt.Sprint(int64(num(q.(map[string]any)["id"])))] = "B"
			}
			code, sub := worker.call("POST", fmt.Sprintf("/api/v1/quiz/items/%d/submit", itemID),
				map[string]any{"answers": answers})
			check(code == http.StatusOK && sub["score"] != nil, "小测提交并计分")
		}
	}

	// 知识卡「做一组相关的题」：同一张卡两次抽到的题一致，且优先命中主题词
	kw := url.QueryEscape("一张图看懂瓦斯超限处置")
	r1 := mustGet("/api/quiz/related?kw="+kw+"&count=5", worker.token)
	r2 := mustGet("/api/quiz/related?kw="+kw+"&count=5", worker.token)
	list1, _ := r1["items"].([]any)
	list2, _ := r2["items"].([]any)
	ids1 := []string{}
	ids2 := []string{}
	for _, it := range list1 {
		ids1 = append(ids1, str(it.(map[string]any)["id"]))
	}
	for _, it := range list2 {
		ids2 = append(ids2, str(it.(map[string]any)["id"]))
	}
	check(len(list1) > 0, fmt.Sprintf("相关题可抽取（%d 道）", len(list1)))
	check(strings.Join(ids1, ",") == strings.Join(ids2, ","), "同一知识卡两次抽题一致")

	// 今日练一练：同一天两次抽题一致
	d1 := mustGet("/api/questions?daily=1&count=5", worker.token)
	d2 := mustGet("/api/questions?daily=1&count=5", worker.token)
	dids := func(m map[string]any) string {
		items, _ := m["items"].([]any)
		out := []string{}
		for _, it := range items {
			out = append(out, str(it.(map[string]any)["id"]))
		}
		return strings.Join(out, ",")
	}
	check(dids(d1) != "" && dids(d1) == dids(d2), "今日练一练当天抽题一致")

	// 分类约束：题目必须选分类，内容必须选主题（与题库共用词表）
	code, _ = admin.call("POST", "/api/v1/quiz/questions", map[string]any{
		"stem": "自检-缺分类", "options": []string{"甲", "乙"}, "answer": "A",
	})
	check(code == http.StatusBadRequest, "题目缺分类会被拒绝")
	code, cc := admin.call("POST", "/api/v1/content", map[string]any{
		"kind": "article", "cat": "知识卡", "topic": "通风瓦斯",
		"title": "自检-内容主题", "body": "主题分类自检", "status": "draft",
	})
	check(code == http.StatusOK, "内容可保存主题分类")
	if code == http.StatusOK {
		_, cl2 := admin.call("GET", "/api/v1/content?kind=article&status=draft", nil)
		foundTopic := false
		for _, it := range asList(cl2) {
			if m, ok := it.(map[string]any); ok && str(m["title"]) == "自检-内容主题" && str(m["topic"]) == "通风瓦斯" {
				foundTopic = true
			}
		}
		check(foundTopic, "内容列表返回主题分类")
		_ = cc
	}

	// 内容配套题目：手工关联后，相关题接口优先返回关联题
	if len(qids) >= 1 {
		firstQ := int64(num(qids[0]))
		code, cq := admin.call("POST", "/api/v1/content", map[string]any{
			"kind": "article", "cat": "知识卡", "topic": "通风瓦斯", "title": "自检-内容配题",
			"body": "内容配题自检", "status": "published", "question_ids": []int64{firstQ},
		})
		cid := str(cq["id"])
		check(code == http.StatusOK && cid != "", "内容可关联配套题目")
		if cid != "" {
			rel := mustGet("/api/quiz/related?content="+cid+"&count=5", worker.token)
			items, _ := rel["items"].([]any)
			check(len(items) == 1 && int64(num(items[0].(map[string]any)["id"])) == firstQ, "相关内容优先返回关联题")
		}
	}

	// 内容局部更新（如下架）不能把已配的题目清空
	if len(qids) >= 1 {
		firstQ := int64(num(qids[0]))
		code, cc := admin.call("POST", "/api/v1/content", map[string]any{
			"kind": "article", "cat": "知识卡", "topic": "通风瓦斯", "title": "自检-局部更新保留配题",
			"body": "自检", "status": "published", "question_ids": []int64{firstQ},
		})
		cid := str(cc["id"])
		check(code == http.StatusOK && cid != "", "内容可先关联题目")
		if cid != "" {
			// 不带 question_ids 再保存一次（模拟下架/改标题）
			code, _ = admin.call("POST", "/api/v1/content", map[string]any{
				"id": cid, "kind": "article", "cat": "知识卡", "topic": "通风瓦斯",
				"title": "自检-局部更新保留配题", "body": "自检", "status": "archived",
			})
			_, cl3 := admin.call("GET", "/api/v1/content?kind=article&status=archived", nil)
			kept := 0
			for _, it := range asList(cl3) {
				if m, ok := it.(map[string]any); ok && str(m["id"]) == cid {
					if arr, ok := m["question_ids"].([]any); ok {
						kept = len(arr)
					}
				}
			}
			check(code == http.StatusOK && kept == 1, "内容局部更新不清空配题")
		}
	}

	// 学习条目小测：条目关联题目优先；没有关联题时按标题相关排序（与网页端规则一致）
	code, liq := admin.call("POST", "/api/v1/learn/items", map[string]any{
		"title": "自检-条目小测规则", "category": "顶板管理", "content": "用于验证条目小测抽题规则",
		"status": "published",
	})
	itemQID := int64(num(liq["id"]))
	check(code == http.StatusOK && itemQID > 0, "可创建学习条目（小测用）")
	if itemQID > 0 {
		iq := mustGet(fmt.Sprintf("/api/learn/items/%d/quiz?count=5", itemQID), worker.token)
		fallbackItems, _ := iq["items"].([]any)
		check(len(fallbackItems) > 0, "条目无关联题时按相关排序抽题")
		code, cq := admin.call("POST", fmt.Sprintf("/api/v1/quiz/questions?item_id=%d", itemQID), map[string]any{
			"stem": "自检-条目专属题", "options": []string{"甲", "乙"}, "answer": "A", "analysis": "自检",
			"category": "顶板管理", "job": "通用",
		})
		newQID := int64(num(cq["id"]))
		if code == http.StatusOK && newQID > 0 {
			_, _ = admin.call("POST", fmt.Sprintf("/api/v1/quiz/questions/%d/status", newQID), map[string]any{"status": "published"})
			iq2 := mustGet(fmt.Sprintf("/api/learn/items/%d/quiz?count=5", itemQID), worker.token)
			strictItems, _ := iq2["items"].([]any)
			check(len(strictItems) == 1 && int64(num(strictItems[0].(map[string]any)["id"])) == newQID, "条目有专属题时只出专属题")
		}
	}

	// 宣贯配套答题：指定题目 → 员工看到题数、可直接取题
	_, qb2 := admin.call("GET", "/api/v1/quiz/questions", nil)
	qList := asList(qb2)
	if len(qList) >= 1 {
		q0 := int64(num(qList[0].(map[string]any)["id"]))
		code, bq := admin.call("POST", "/api/v1/broadcast/tasks", map[string]any{
			"title": "自检-宣贯配套答题", "content": "用于验证宣贯答题", "publish": true,
			"question_ids": []int64{q0},
		})
		bqID := int64(num(bq["id"]))
		check(code == http.StatusOK && bqID > 0, "宣贯可指定配套题目")
		ns := mustGet("/api/notices", worker.token)
		var hitQ int
		foundBQ := false
		nsItems, _ := ns["items"].([]any)
		for _, it := range nsItems {
			if m, ok := it.(map[string]any); ok && int64(num(m["id"])) == bqID {
				foundBQ = true
				hitQ = int(num(m["questions"]))
			}
		}
		check(foundBQ && hitQ == 1, fmt.Sprintf("宣贯显示配套题数（%d）", hitQ))
		nq := mustGet(fmt.Sprintf("/api/notice/quiz?id=%d", bqID), worker.token)
		items, _ := nq["items"].([]any)
		check(len(items) == 1, "宣贯答题可取到指定题目")
	}

	_, bc := admin.call("POST", "/api/v1/broadcast/tasks", map[string]any{
		"title": "雨季顶板管理专项宣贯", "content": "各队组织学习顶板管理条款，班前会宣讲并签到。",
		"doc_ids": []int64{docID}, "require_ack": true, "publish": true,
	})
	check(int64(num(bc["id"])) > 0, "宣贯任务已发布")
	_, mine := worker.call("GET", "/api/v1/broadcast/mine?pending=true", nil)
	mineList := asList(mine)
	check(len(mineList) > 0, "员工收到待签收宣贯")
	if len(mineList) > 0 {
		taskID := int64(num(mineList[0].(map[string]any)["id"]))
		code, _ = worker.call("POST", fmt.Sprintf("/api/v1/broadcast/tasks/%d/ack", taskID),
			map[string]any{"ack": true})
		check(code == http.StatusOK, "宣贯签收成功")
	}

	_, qs := admin.call("GET", "/api/v1/quiz/items/1/questions", nil)
	paperQs := asList(qs)
	ids := make([]int64, 0, len(paperQs))
	for _, q := range paperQs {
		ids = append(ids, int64(num(q.(map[string]any)["id"])))
	}
	if len(ids) == 0 {
		ids = []int64{1, 2}
	}
	_, p := admin.call("POST", "/api/v1/exam/papers", map[string]any{
		"title": "顶板与瓦斯月度考试", "question_ids": ids, "pass_score": 60, "duration_min": 30,
	})
	paperID := int64(num(p["id"]))
	check(paperID > 0, "试卷创建成功")
	code, _ = admin.call("POST", fmt.Sprintf("/api/v1/exam/papers/%d/publish", paperID), nil)
	check(code == http.StatusOK, "试卷已发布")

	code, ex := worker.call("POST", fmt.Sprintf("/api/v1/exam/papers/%d/start", paperID), nil)
	check(code == http.StatusOK, "开始考试成功")
	examQs := asList(map[string]any{"list": ex["questions"]})
	if len(examQs) > 0 {
		check(str(examQs[0].(map[string]any)["answer"]) == "", "考试题目不含答案")
	}
	answers := map[string]string{}
	for _, q := range examQs {
		answers[fmt.Sprint(int64(num(q.(map[string]any)["id"])))] = "B"
	}
	code, sub := worker.call("POST", fmt.Sprintf("/api/v1/exam/papers/%d/submit", paperID),
		map[string]any{"answers": answers})
	check(code == http.StatusOK && sub["score"] != nil, "交卷并计分")
	code, _ = worker.call("POST", fmt.Sprintf("/api/v1/exam/papers/%d/submit", paperID),
		map[string]any{"answers": answers})
	check(code == http.StatusConflict, "重复交卷返回 409")

	section("S7 问题闭环")
	_, iss := worker.call("POST", "/api/v1/issues", map[string]any{
		"title": "1302 工作面端头支护不足", "description": "端头 3 架棚梁未按规程架设，存在空顶。",
		"severity": "high", "cate_id": 1, "location": "1302 工作面端头 3# 架",
	})
	issueID := int64(num(iss["id"]))
	check(issueID > 0, "问题上报成功")

	// 岗位快照：上报时取上报人岗位；报表按岗位分布；日报/周报可预览
	_, meInfo := worker.call("GET", "/api/v1/auth/me", nil)
	userPost := ""
	if u, ok := meInfo["user"].(map[string]any); ok {
		userPost = str(u["post"])
	}
	check(str(iss["post"]) == userPost, fmt.Sprintf("问题记录上报人岗位（%q）", str(iss["post"])))

	// 地点与现场照片
	code, detail := worker.call("GET", fmt.Sprintf("/api/v1/issues/%d", issueID), nil)
	check(code == http.StatusOK && str(detail["location"]) == "1302 工作面端头 3# 架", "问题记录上报地点")
	png := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	code, _ = uploadBytes(fmt.Sprintf("/api/v1/issues/%d/attachments", issueID), "site.png", worker.token, png)
	check(code == http.StatusOK, "问题可上传现场照片")
	code, atts := worker.raw("GET", fmt.Sprintf("/api/v1/issues/%d/attachments", issueID))
	check(code == http.StatusOK && strings.Contains(atts, "site.png"), "详情能看到现场照片")

	_, learnRep := admin.call("GET", "/api/v1/reports/learning", nil)
	check(len(asList(map[string]any{"list": learnRep["by_post"]})) > 0, "学习报表按岗位分组")
	_, issueRep := admin.call("GET", "/api/v1/reports/issues?days=14", nil)
	wantPost := userPost
	if wantPost == "" {
		wantPost = "未填岗位"
	}
	hasPost := false
	for _, it := range asList(map[string]any{"list": issueRep["by_post"]}) {
		if m, ok := it.(map[string]any); ok && str(m["post"]) == wantPost {
			hasPost = true
		}
	}
	check(hasPost, "报表按岗位分布包含上报岗位")

	code, dg := admin.call("GET", "/api/v1/reports/issue-digest?period=daily", nil)
	check(code == http.StatusOK && strings.Contains(str(dg["title"]), "隐患日报"), "隐患日报可预览")
	check(strings.Contains(str(dg["body"]), "未闭环"), "日报正文含未闭环统计")
	code, dgw := admin.call("GET", "/api/v1/reports/issue-digest?period=weekly", nil)
	check(code == http.StatusOK && strings.Contains(str(dgw["title"]), "隐患周报"), "隐患周报可预览")
	code, _ = worker.call("GET", "/api/v1/reports/issue-digest?period=daily", nil)
	check(code == http.StatusForbidden, "员工无权查看隐患报表")

	// 并发状态迁移：两个动作同时提交，事务保护下只有一个生效
	_, iss2 := worker.call("POST", "/api/v1/issues", map[string]any{
		"title": "并发受理用例", "description": "用于验证同一单据的并发受理。", "severity": "low",
	})
	concurrentID := int64(num(iss2["id"]))
	if concurrentID > 0 {
		var wg sync.WaitGroup
		codes := make([]int, 2)
		wg.Add(2)
		go func() {
			defer wg.Done()
			codes[0], _ = leader.call("POST", fmt.Sprintf("/api/v1/issues/%d/accept", concurrentID),
				map[string]any{"comment": "并发 A"})
		}()
		go func() {
			defer wg.Done()
			codes[1], _ = admin.call("POST", fmt.Sprintf("/api/v1/issues/%d/accept", concurrentID),
				map[string]any{"comment": "并发 B"})
		}()
		wg.Wait()
		okCount, conflictCount := 0, 0
		for _, c := range codes {
			switch c {
			case http.StatusOK:
				okCount++
			case http.StatusConflict:
				conflictCount++
			}
		}
		check(okCount == 1 && conflictCount == 1,
			fmt.Sprintf("并发提交两个动作只有一条生效（200×%d / 409×%d）", okCount, conflictCount))
	}

	code, _ = worker.call("POST", fmt.Sprintf("/api/v1/issues/%d/rectify", issueID),
		map[string]any{"result": "未受理先整改"})
	check(code == http.StatusConflict, "跨状态操作返回 409")

	code, _ = leader.call("POST", fmt.Sprintf("/api/v1/issues/%d/accept", issueID),
		map[string]any{"comment": "立即整改"})
	check(code == http.StatusOK, "区队长受理")

	code, _ = worker.call("POST", fmt.Sprintf("/api/v1/issues/%d/rectify", issueID),
		map[string]any{"result": "已补架棚梁并加固，现场验收合格"})
	check(code == http.StatusOK, "整改提交")

	code, _ = leader.call("POST", fmt.Sprintf("/api/v1/issues/%d/verify", issueID),
		map[string]any{"pass": true, "comment": "现场验收通过"})
	check(code == http.StatusOK, "验收通过")

	code, _ = leader.call("POST", fmt.Sprintf("/api/v1/issues/%d/close", issueID),
		map[string]any{"comment": "闭环"})
	check(code == http.StatusOK, "问题闭环")

	_, flow := admin.call("GET", fmt.Sprintf("/api/v1/issues/%d/flow", issueID), nil)
	check(len(asList(flow)) == 5, fmt.Sprintf("流转记录 %d 条且只增不改", len(asList(flow))))

	_, stats := leader.call("GET", "/api/v1/issues/stats", nil)
	check(stats["closed"] != nil || stats["verified"] != nil, "问题统计可读")

	// 附件：上传后必须能按原内容下载回来
	payload := []byte("隐患现场照片占位内容 2026-11-12")
	code, attBody := uploadBytes(fmt.Sprintf("/api/v1/issues/%d/attachments", issueID),
		"现场照片.txt", worker.token, payload)
	check(code == http.StatusOK, "附件上传成功")
	attID := int64(0)
	if code == http.StatusOK {
		var env struct {
			Data struct {
				ID int64 `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal([]byte(attBody), &env)
		attID = env.Data.ID
	}
	check(attID > 0, "附件返回记录 id")
	if attID > 0 {
		code, got := getBytes(fmt.Sprintf("/api/v1/issues/%d/attachments/%d", issueID, attID), worker.token)
		check(code == http.StatusOK && bytes.Equal(got, payload), "附件可下载且内容一致")
	}

	section("看板与导出")
	_, dash := admin.call("GET", "/api/v1/dashboard", nil)
	check(dash["learn_completion"] != nil, "学习完成率可读")
	check(dash["exam_pass_rate"] != nil, "考试通过率可读")
	check(dash["broadcast_ack_rate"] != nil, "宣贯签收率可读")
	check(fmt.Sprint(dash["chunks"]) != "0", "切片计数非零")

	code, body := admin.raw("GET", "/api/v1/learn/export")
	check(code == http.StatusOK && strings.Contains(body, "姓名"), "学习记录可导出 CSV")
	code, body = admin.raw("GET", "/api/v1/exam/export")
	check(code == http.StatusOK && strings.Contains(body, "部门"), "考试成绩可导出 CSV")
	code, body = admin.raw("GET", "/api/v1/audit/export")
	check(code == http.StatusOK && strings.Contains(body, "时间"), "审计日志可导出 CSV")

	metricsCode, metricsBody := admin.raw("GET", "/metrics")
	check(metricsCode == http.StatusOK, "metrics 接口可访问")
	check(strings.Contains(metricsBody, "coalrag_docs_published") &&
		strings.Contains(metricsBody, "coalrag_http_requests_total"), "metrics 输出关键指标")

	_, tasks := admin.call("GET", "/api/v1/tasks?page_size=50", nil)
	taskList := asList(tasks)
	check(len(taskList) > 0, fmt.Sprintf("任务表记录 %d 条", len(taskList)))
	// 解析失败用例会合法地产生一条 failed 的 doc_parse 任务，其余类型不应失败。
	unexpectedFailed := 0
	failedParse := 0
	for _, t := range taskList {
		m := t.(map[string]any)
		if str(m["status"]) != "failed" {
			continue
		}
		if str(m["kind"]) == "doc_parse" {
			failedParse++
			continue
		}
		unexpectedFailed++
	}
	check(unexpectedFailed == 0, fmt.Sprintf("无异常失败任务（解析失败 %d 条为用例预期）", failedParse))

	_, audit := admin.call("GET", "/api/v1/audit?page_size=20", nil)
	check(len(asList(audit)) > 0, "审计日志有记录")

	fmt.Printf("\n===== 自测结果：通过 %d 项，失败 %d 项，用时 %s =====\n",
		passed, failures, time.Since(started).Round(time.Second))
	if failures > 0 {
		os.Exit(1)
	}
	fmt.Println("全部通过")
}

// ---------- 工具 ----------

type evalCase struct {
	Question     string `json:"question"`
	ExpectClause string `json:"expect_clause"`
	Answerable   bool   `json:"answerable"`
}

func loadEvalCases(path string) ([]evalCase, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f struct {
		Cases []evalCase `json:"cases"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	return f.Cases, nil
}

// runRetrievalEval 用方案要求的题量跑检索评测：命中率可统计并留档。
func runRetrievalEval(s *session, path string, wantTotal int, minRate float64) {
	cases, err := loadEvalCases(path)
	if err != nil {
		check(false, "读取评测集 "+path+": "+err.Error())
		return
	}
	check(len(cases) == wantTotal, fmt.Sprintf("检索评测集 %d 题（方案要求 %d）", len(cases), wantTotal))
	code, rr := s.call("POST", "/api/v1/eval/retrieval", map[string]any{"cases": cases, "top_k": 6})
	report, _ := rr["report"].(map[string]any)
	check(code == http.StatusOK && int(num(report["total"])) == wantTotal, "检索评测覆盖全部题目")
	check(num(report["hit_rate"]) >= minRate,
		fmt.Sprintf("检索 topK=6 命中率 %.2f（%d/%d）", num(report["hit_rate"]), int(num(report["hits"])), int(num(report["total"]))))
	check(rr["saved"] != nil, "检索评测报告已落盘")
}

// runQAEval 跑完整问答链路：可回答的必须带正确条款，不可回答的必须兜底。
func runQAEval(s *session, path string, wantTotal int, minAcc float64) {
	cases, err := loadEvalCases(path)
	if err != nil {
		check(false, "读取评测集 "+path+": "+err.Error())
		return
	}
	check(len(cases) == wantTotal, fmt.Sprintf("问答评测集 %d 题（方案要求 %d）", len(cases), wantTotal))
	code, qr := s.call("POST", "/api/v1/eval/qa", map[string]any{"cases": cases})
	report, _ := qr["report"].(map[string]any)
	check(code == http.StatusOK && int(num(report["total"])) == wantTotal, "问答评测覆盖全部题目")
	check(num(report["accuracy"]) >= minAcc, fmt.Sprintf("问答评测准确率 %.2f", num(report["accuracy"])))

	// 方案 S5 的判据：可回答的必须带条款号且原文可打开（引用只能来自检索结果，
	// 服务端已校验），无依据的走兜底、不得编造条款号。逐条核对这两点。
	missingCitation := 0
	items, _ := report["items"].([]any)
	for _, raw := range items {
		it, _ := raw.(map[string]any)
		cites, _ := it["citations"].([]any)
		if it["answered"] == true && len(cites) == 0 {
			missingCitation++
		}
	}
	check(missingCitation == 0, "已回答的问题都带条款号")
	check(num(report["mismatch"]) <= 1,
		fmt.Sprintf("错引条款 %d 条（相邻条款混淆，靠评测暴露）", int(num(report["mismatch"]))))
	check(num(report["false_positive"]) <= 1,
		fmt.Sprintf("不可回答问题误答 %d 条", int(num(report["false_positive"]))))
	check(num(report["answered"])+num(report["fallback"]) == float64(wantTotal), "回答与兜底数量守恒")
	check(qr["saved"] != nil, "问答评测报告已落盘")
}

func section(name string) { fmt.Printf("\n----- %s -----\n", name) }

func check(cond bool, msg string) {
	if cond {
		passed++
		fmt.Printf("  PASS  %s\n", msg)
		return
	}
	failures++
	fmt.Printf("  FAIL  %s\n", msg)
}

type session struct{ token string }

func login(username, password string) *session {
	code, body := callRaw("POST", "/api/v1/auth/login", "", map[string]any{
		"username": username, "password": password,
	})
	if code != http.StatusOK {
		fmt.Printf("  ERR   登录 %s 失败: %d %v\n", username, code, body["message"])
		return &session{}
	}
	data, _ := body["data"].(map[string]any)
	token, _ := data["token"].(string)
	return &session{token: token}
}

func loginCode(username, password string) int {
	code, _ := callRaw("POST", "/api/v1/auth/login", "", map[string]any{
		"username": username, "password": password,
	})
	return code
}

// call 统一把响应 data 归一为 map；数组数据放进 list 字段。
func (s *session) call(method, path string, payload any) (int, map[string]any) {
	code, body := callRaw(method, path, s.token, payload)
	out := map[string]any{}
	switch d := body["data"].(type) {
	case map[string]any:
		out = d
	case []any:
		out["list"] = d
	}
	if msg, ok := body["message"].(string); ok {
		out["_message"] = msg
	}
	return code, out
}

func (s *session) raw(method, path string) (int, string) {
	return rawRequest(method, path, s.token, nil)
}

func mustGet(path, token string) map[string]any {
	_, body := callRaw("GET", path, token, nil)
	return body
}

func mustText(path, token string) string {
	code, body := rawRequest("GET", path, token, nil)
	if code != http.StatusOK {
		return ""
	}
	return body
}

func callRaw(method, path, token string, payload any) (int, map[string]any) {
	var body io.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		body = bytes.NewReader(b)
	}
	code, text := rawRequest(method, path, token, body)
	out := map[string]any{}
	if text != "" {
		_ = json.Unmarshal([]byte(text), &out)
	}
	return code, out
}

func rawRequest(method, path, token string, body io.Reader) (int, string) {
	req, err := http.NewRequest(method, *baseURL+path, body)
	if err != nil {
		fmt.Printf("  ERR   构造请求失败: %v\n", err)
		return 0, ""
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Printf("  ERR   请求 %s %s 失败: %v\n", method, path, err)
		return 0, ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// uploadBytes 以 multipart 上传内存内容，返回状态码与响应体。
func uploadBytes(path, filename, token string, content []byte) (int, string) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		return 0, ""
	}
	if _, err := part.Write(content); err != nil {
		return 0, ""
	}
	if err := w.Close(); err != nil {
		return 0, ""
	}
	req, err := http.NewRequest("POST", *baseURL+path, &buf)
	if err != nil {
		return 0, ""
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// getBytes 下载二进制内容。
func getBytes(path, token string) (int, []byte) {
	req, err := http.NewRequest("GET", *baseURL+path, nil)
	if err != nil {
		return 0, nil
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

type uploadResult struct {
	ID        int64
	Duplicate bool
}

// uploadDoc 上传文档并解出 {doc, duplicate} 结构。
func uploadDoc(s *session, path string, fields map[string]string) uploadResult {
	f, err := os.Open(path)
	if err != nil {
		fmt.Printf("  ERR   打开文档失败: %v\n", err)
		return uploadResult{}
	}
	defer f.Close()

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", filepath.Base(path))
	if err != nil {
		return uploadResult{}
	}
	if _, err := io.Copy(part, f); err != nil {
		return uploadResult{}
	}
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	_ = w.Close()

	req, _ := http.NewRequest("POST", *baseURL+"/api/v1/docs", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+s.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Printf("  ERR   上传失败: %v\n", err)
		return uploadResult{}
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var out struct {
		Data struct {
			Doc struct {
				ID int64 `json:"id"`
			} `json:"doc"`
			Duplicate bool `json:"duplicate"`
		} `json:"data"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(b, &out)
	if resp.StatusCode != http.StatusOK {
		fmt.Printf("  ERR   上传返回 %d: %s\n", resp.StatusCode, out.Message)
	}
	return uploadResult{ID: out.Data.Doc.ID, Duplicate: out.Data.Duplicate}
}

// uploadedDocID 从上传接口的响应里取文档 ID（含去重复用的情况）。
func uploadedDocID(body string) int64 {
	var env struct {
		Data struct {
			Doc struct {
				ID int64 `json:"id"`
			} `json:"doc"`
		} `json:"data"`
	}
	_ = json.Unmarshal([]byte(body), &env)
	return env.Data.Doc.ID
}

func waitDoc(docID int64, s *session, want string, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	last := ""
	for time.Now().Before(deadline) {
		_, doc := s.call("GET", fmt.Sprintf("/api/v1/docs/%d", docID), nil)
		last = str(doc["status"])
		if last == want {
			check(true, fmt.Sprintf("文档状态进入 %s", want))
			return
		}
		if last == "failed" {
			check(false, "文档解析失败: "+str(doc["error_msg"]))
			return
		}
		time.Sleep(time.Second)
	}
	check(false, fmt.Sprintf("等待文档状态 %s 超时，当前 %s", want, last))
}

func asList(m map[string]any) []any {
	if v, ok := m["list"].([]any); ok {
		return v
	}
	if v, ok := m["hits"].([]any); ok {
		return v
	}
	return nil
}

func sub(m map[string]any, key, field string) string {
	if v, ok := m[key].(map[string]any); ok {
		return str(v[field])
	}
	return ""
}

func str(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func num(v any) float64 {
	f, _ := v.(float64)
	return f
}
