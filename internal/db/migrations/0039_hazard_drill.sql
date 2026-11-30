-- 0039 隐患辨识训练：题库 + 作答记录
create table if not exists hazard_drill (
    id         bigserial primary key,
    title      text not null,
    image_url  text not null,
    options    jsonb not null default '[]'::jsonb,
    answer     int not null default 0,
    analysis   text not null default '',
    post       text not null default '',
    level      text not null default 'normal' check (level in ('low','normal','high')),
    status     text not null default 'published' check (status in ('draft','published')),
    created_by bigint references org_user(id) on delete set null,
    created_at timestamptz not null default now()
);
create index if not exists hazard_drill_post_idx on hazard_drill (post, status);

create table if not exists hazard_drill_record (
    id         bigserial primary key,
    drill_id   bigint not null references hazard_drill(id) on delete cascade,
    user_id    bigint not null references org_user(id) on delete cascade,
    choice     int not null default -1,
    correct    boolean not null default false,
    created_at timestamptz not null default now()
);
create index if not exists hazard_drill_record_user_idx on hazard_drill_record (user_id, id desc);

-- 权限：管理员/安全科/培训员可维护；员工只读 + 作答
insert into role_policy (role, resource, action, scope) values
    ('admin',       'drill', 'read',  'all'),
    ('admin',       'drill', 'write', 'all'),
    ('safety',      'drill', 'read',  'all'),
    ('safety',      'drill', 'write', 'all'),
    ('trainer',     'drill', 'read',  'all'),
    ('trainer',     'drill', 'write', 'all'),
    ('employee',    'drill', 'read',  'self'),
    ('dept_leader', 'drill', 'read',  'dept')
on conflict (role, resource, action) do nothing;
