-- 0043 题库与内容分类对齐：统一主题词表，补历史数据的分类/岗位。
-- 主题：顶板管理、通风瓦斯、机电运输、防治水、爆破、职业健康、通用

-- 1) 题目岗位：优先取所属学习条目岗位，没有则「通用」
update quiz_question q
set job = coalesce(nullif(li.post, ''), '通用')
from learn_item li
where li.id = q.item_id and coalesce(q.job, '') = '';

update quiz_question set job = '通用' where coalesce(job, '') = '';

-- 2) 题目分类：按题干关键词归类，识别不了的归「通用」
update quiz_question
set category = case
    when stem ~ '顶板|支护|冒顶|片帮|敲帮' then '顶板管理'
    when stem ~ '瓦斯|通风|停风|局扇|风量' then '通风瓦斯'
    when stem ~ '机电|电气|检修|停电|送电|闭锁|运输|皮带|绞车|提升' then '机电运输'
    when stem ~ '防治水|透水|水害' then '防治水'
    when stem ~ '爆破|火工' then '爆破'
    when stem ~ '粉尘|职业健康' then '职业健康'
    else '通用'
end
where coalesce(category, '') = '';

-- 3) 内容主题：写进 payload.topic，按标题关键词归类
update content_item
set payload = payload || jsonb_build_object('topic', case
    when title ~ '瓦斯|通风' then '通风瓦斯'
    when title ~ '顶板|支护|冒顶|片帮' then '顶板管理'
    when title ~ '机电|电气|检修|运输|皮带|绞车' then '机电运输'
    when title ~ '防治水|透水|水害|水' then '防治水'
    when title ~ '爆破|火工' then '爆破'
    when title ~ '粉尘|职业健康' then '职业健康'
    else '通用'
end)
where coalesce(payload->>'topic', '') = '';
