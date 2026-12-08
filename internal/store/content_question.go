package store

import "context"

// SetContentQuestions 覆盖保存内容的配套题目。
func (s *Store) SetContentQuestions(ctx context.Context, contentID string, ids []int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `delete from content_question where content_id=$1`, contentID); err != nil {
		return wrapErr("清理内容题目", err)
	}
	for i, qid := range ids {
		if qid <= 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `insert into content_question (content_id, question_id, sort)
			values ($1,$2,$3) on conflict do nothing`, contentID, qid, i); err != nil {
			return wrapErr("保存内容题目", err)
		}
	}
	return tx.Commit(ctx)
}

// ContentQuestionIDs 取内容关联的题目 id。
func (s *Store) ContentQuestionIDs(ctx context.Context, contentID string) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `select question_id from content_question where content_id=$1 order by sort, question_id`, contentID)
	if err != nil {
		return nil, wrapErr("查询内容题目", err)
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return out, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ContentQuestionsMap 批量取多条内容的题目 id，供列表页使用。
func (s *Store) ContentQuestionsMap(ctx context.Context, contentIDs []string) (map[string][]int64, error) {
	out := map[string][]int64{}
	if len(contentIDs) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `select content_id, question_id from content_question
		where content_id = any($1) order by content_id, sort, question_id`, contentIDs)
	if err != nil {
		return out, wrapErr("查询内容题目", err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid string
		var qid int64
		if err := rows.Scan(&cid, &qid); err != nil {
			return out, err
		}
		out[cid] = append(out[cid], qid)
	}
	return out, rows.Err()
}

// CompatQuestionsByContent 取内容关联且已发布的题目（顺序按关联顺序）。
func (s *Store) CompatQuestionsByContent(ctx context.Context, contentID string, limit int) ([]CompatQuestion, error) {
	if limit <= 0 {
		limit = 5
	}
	rows, err := s.pool.Query(ctx, `select q.id, q.stem, q.options, q.answer, coalesce(q.analysis,''),
		coalesce(nullif(q.job,''), li.post, ''), coalesce(nullif(q.category,''), li.category, '')
		from content_question cq
		join quiz_question q on q.id=cq.question_id
		left join learn_item li on li.id=q.item_id
		where cq.content_id=$1 and q.status='published'
		order by cq.sort, q.id limit $2`, contentID, limit)
	if err != nil {
		return nil, wrapErr("查询内容题目", err)
	}
	defer rows.Close()
	out := []CompatQuestion{}
	for rows.Next() {
		var q CompatQuestion
		if err := rows.Scan(&q.ID, &q.Stem, &q.Options, &q.Answer, &q.Analysis, &q.Job, &q.Category); err != nil {
			return out, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// CountPublishedQuestionsByCategory 统计某主题下的已发布题量（发布校验用）。
func (s *Store) CountPublishedQuestionsByCategory(ctx context.Context, category string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `select count(*) from quiz_question
		where status='published' and category=$1`, category).Scan(&n)
	return n, wrapErr("统计主题题量", err)
}
