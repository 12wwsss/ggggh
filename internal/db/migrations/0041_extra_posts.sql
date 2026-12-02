-- 0041 兼任岗位：一个员工可能同时是班长+电工，考试按岗位分发时要能收到多个岗位的卷子。
alter table org_user add column if not exists extra_posts text[] not null default '{}';
create index if not exists org_user_extra_posts_idx on org_user using gin (extra_posts);
