-- 0037 隐患地点：井下没有 GPS，地点以文本记录；后续可扩展坐标。
alter table issue add column if not exists location text not null default '';
create index if not exists issue_location_idx on issue (location);
