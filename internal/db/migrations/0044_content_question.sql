-- 0044 内容与题目关联：知识卡可手工指定配套题目（可选），不指定则按主题匹配。
create table if not exists content_question (
    content_id  text not null references content_item(id) on delete cascade,
    question_id bigint not null references quiz_question(id) on delete cascade,
    sort        int not null default 0,
    primary key (content_id, question_id)
);
create index if not exists content_question_q_idx on content_question (question_id);
