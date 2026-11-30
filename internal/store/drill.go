package store

import (
	"context"
	"encoding/json"
	"time"

	"coalrag/internal/model"
)

// HazardDrill 隐患辨识训练题。
type HazardDrill struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	ImageURL  string    `json:"image_url"`
	Options   []string  `json:"options"`
	Answer    int       `json:"answer"`
	Analysis  string    `json:"analysis"`
	Post      string    `json:"post"`
	Level     string    `json:"level"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// HazardDrillRecord 一次作答记录。
type HazardDrillRecord struct {
	ID        int64     `json:"id"`
	DrillID   int64     `json:"drill_id"`
	UserID    int64     `json:"user_id"`
	Choice    int       `json:"choice"`
	Correct   bool      `json:"correct"`
	CreatedAt time.Time `json:"created_at"`
}

const drillCols = `id, title, image_url, options, answer, coalesce(analysis,''),
	coalesce(post,''), level, status, created_at`

func scanDrill(row rowScanner) (*HazardDrill, error) {
	var d HazardDrill
	var opts []byte
	if err := row.Scan(&d.ID, &d.Title, &d.ImageURL, &opts, &d.Answer, &d.Analysis,
		&d.Post, &d.Level, &d.Status, &d.CreatedAt); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(opts, &d.Options)
	if d.Options == nil {
		d.Options = []string{}
	}
	return &d, nil
}

// ListDrills 按岗位列出训练题：全员可见（post 为空）或本岗位。
func (s *Store) ListDrills(ctx context.Context, post, status string, limit, offset int) ([]HazardDrill, int, error) {
	rows, err := s.pool.Query(ctx, `select `+drillCols+`, count(*) over() as total
		from hazard_drill
		where ($1='' or status=$1) and ($2='' or coalesce(post,'')='' or post=$2)
		order by id desc limit $3 offset $4`, status, post, limit, offset)
	if err != nil {
		return nil, 0, wrapErr("查询辨识训练", err)
	}
	defer rows.Close()
	out := []HazardDrill{}
	total := 0
	for rows.Next() {
		var d HazardDrill
		var opts []byte
		if err := rows.Scan(&d.ID, &d.Title, &d.ImageURL, &opts, &d.Answer, &d.Analysis,
			&d.Post, &d.Level, &d.Status, &d.CreatedAt, &total); err != nil {
			return nil, 0, err
		}
		_ = json.Unmarshal(opts, &d.Options)
		if d.Options == nil {
			d.Options = []string{}
		}
		out = append(out, d)
	}
	return out, total, rows.Err()
}

// GetDrill 取单题。
func (s *Store) GetDrill(ctx context.Context, id int64) (*HazardDrill, error) {
	row := s.pool.QueryRow(ctx, `select `+drillCols+` from hazard_drill where id=$1`, id)
	d, err := scanDrill(row)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, wrapErr("查询辨识训练", err)
	}
	return d, nil
}

// CreateDrill 新建训练题。
func (s *Store) CreateDrill(ctx context.Context, d *HazardDrill) (int64, error) {
	opts, _ := json.Marshal(d.Options)
	var id int64
	err := s.pool.QueryRow(ctx, `insert into hazard_drill
		(title, image_url, options, answer, analysis, post, level, status)
		values ($1,$2,$3,$4,$5,$6,$7,$8) returning id`,
		d.Title, d.ImageURL, opts, d.Answer, d.Analysis, d.Post, d.Level, d.Status).Scan(&id)
	return id, wrapErr("新建辨识训练", err)
}

// UpdateDrill 修改训练题。
func (s *Store) UpdateDrill(ctx context.Context, d *HazardDrill) error {
	opts, _ := json.Marshal(d.Options)
	tag, err := s.pool.Exec(ctx, `update hazard_drill
		set title=$2, image_url=$3, options=$4, answer=$5, analysis=$6, post=$7, level=$8, status=$9
		where id=$1`,
		d.ID, d.Title, d.ImageURL, opts, d.Answer, d.Analysis, d.Post, d.Level, d.Status)
	if err != nil {
		return wrapErr("修改辨识训练", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteDrill 删除训练题。
func (s *Store) DeleteDrill(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `delete from hazard_drill where id=$1`, id)
	if err != nil {
		return wrapErr("删除辨识训练", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// AddDrillRecord 记录一次作答。
func (s *Store) AddDrillRecord(ctx context.Context, r *HazardDrillRecord) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `insert into hazard_drill_record (drill_id, user_id, choice, correct)
		values ($1,$2,$3,$4) returning id`, r.DrillID, r.UserID, r.Choice, r.Correct).Scan(&id)
	return id, wrapErr("记录辨识作答", err)
}

// DrillDoneMap 返回用户做过的题最后一次是否答对。
func (s *Store) DrillDoneMap(ctx context.Context, userID int64) (map[int64]bool, error) {
	rows, err := s.pool.Query(ctx, `select distinct on (drill_id) drill_id, correct
		from hazard_drill_record where user_id=$1 order by drill_id, id desc`, userID)
	if err != nil {
		return nil, wrapErr("查询辨识记录", err)
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		var ok bool
		if err := rows.Scan(&id, &ok); err != nil {
			return nil, err
		}
		out[id] = ok
	}
	return out, rows.Err()
}

// DrillStats 统计用户完成数与正确数。
func (s *Store) DrillStats(ctx context.Context, userID int64) (done, correct int, err error) {
	err = s.pool.QueryRow(ctx, `select count(distinct drill_id),
		count(distinct drill_id) filter (where correct)
		from hazard_drill_record where user_id=$1`, userID).Scan(&done, &correct)
	if err != nil {
		return 0, 0, wrapErr("统计辨识训练", err)
	}
	return done, correct, nil
}

var _ = model.User{}
