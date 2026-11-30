-- 0036 试卷按岗位发放：空字符串表示通用（不限岗位）。
alter table exam_paper add column if not exists job text not null default '';
create index if not exists exam_paper_job_idx on exam_paper (job);
