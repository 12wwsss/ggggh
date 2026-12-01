-- 0040 角色权限对齐：后台菜单对 safety/trainer/dept_leader 可见，
-- 但 role_policy 少了对应写权限，导致页面能进、保存 403。
insert into role_policy (role, resource, action, scope) values
    ('safety',      'learn',     'write', 'all'),
    ('safety',      'exam',      'write', 'all'),
    ('safety',      'broadcast', 'write', 'all'),
    ('safety',      'training',  'read',  'all'),
    ('safety',      'training',  'write', 'all'),
    ('trainer',     'exam',      'write', 'all'),
    ('trainer',     'broadcast', 'write', 'all'),
    ('dept_leader', 'training',  'read',  'dept'),
    ('dept_leader', 'training',  'write', 'dept')
on conflict (role, resource, action) do update set scope = excluded.scope;
