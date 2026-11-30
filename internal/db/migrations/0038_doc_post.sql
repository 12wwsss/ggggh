-- 0038 知识库按岗位授权：空字符串表示全员可见。
alter table doc add column if not exists post text not null default '';
create index if not exists doc_post_idx on doc (post);
