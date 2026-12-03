-- 0042 宣贯配套答题：可给每条宣贯指定题目；为空时按岗位从题库抽。
alter table broadcast_task add column if not exists question_ids bigint[] not null default '{}';
