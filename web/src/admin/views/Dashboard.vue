<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../../shared/http'
import { fmtTime, pct } from '../../shared/format'

const router = useRouter()
const data = ref(null)
const learn = ref(null)
const wrong = ref(null)
const issues = ref(null)
const loading = ref(true)
const refreshedAt = ref('')

async function load() {
  loading.value = true
  try {
    const [d, lr, wr, ir] = await Promise.all([
      api.get('/api/v1/dashboard'),
      api.get('/api/v1/reports/learning').catch(() => null),
      api.get('/api/v1/reports/wrong', { limit: 5 }).catch(() => null),
      api.get('/api/v1/reports/issues', { days: 14 }).catch(() => null),
    ])
    data.value = d
    learn.value = lr
    wrong.value = wr
    issues.value = ir
    refreshedAt.value = fmtTime(new Date())
  } finally {
    loading.value = false
  }
}

onMounted(load)

// 近 14 天问题上报/闭环趋势：用 SVG 折线，不引入图表库
const trend = computed(() => {
  const daily = issues.value?.daily || []
  const max = Math.max(1, ...daily.map((d) => Math.max(d.reported || 0, d.closed || 0)))
  const w = 640
  const h = 140
  const pad = 24
  const step = daily.length > 1 ? (w - pad * 2) / (daily.length - 1) : 0
  const y = (v) => h - pad - ((v || 0) / max) * (h - pad * 2)
  const line = (key) =>
    daily.map((d, i) => `${i === 0 ? 'M' : 'L'}${pad + i * step},${y(d[key])}`).join(' ')
  return {
    daily,
    max,
    w,
    h,
    pad,
    step,
    reported: line('reported'),
    closed: line('closed'),
    y,
    labels: daily.map((d, i) => ({ x: pad + i * step, text: (d.date || '').slice(5) })).filter((_, i) => i % Math.max(1, Math.ceil(daily.length / 5)) === 0),
  }
})

const ticks = (rate) => {
  const on = Math.round(Math.max(0, Math.min(1, rate)) * 20)
  return Array.from({ length: 20 }, (_, i) => i < on)
}

const metrics = computed(() => {
  const d = data.value || {}
  return [
    {
      key: 'learn',
      name: '学习完成率',
      value: pct(d.learn_completion),
      raw: d.learn_completion || 0,
      note: `${d.learn_completed || 0} / ${d.learn_expected || 0} 人次`,
    },
    {
      key: 'exam',
      name: '考试通过率',
      value: pct(d.exam_pass_rate),
      raw: d.exam_pass_rate || 0,
      note: `${d.exam_passed || 0} / ${d.exam_submitted || 0} 人`,
    },
    {
      key: 'broadcast',
      name: '宣贯签收率',
      value: pct(d.broadcast_ack_rate),
      raw: d.broadcast_ack_rate || 0,
      note: `${d.broadcast_ack || 0} / ${d.broadcast_total || 0} 人次`,
    },
  ]
})
</script>

<template>
  <div v-loading="loading">
    <div
      v-if="data && (data.issues_open > 0 || data.issues_overdue > 0)"
      class="alert-strip"
      @click="router.push('/issues')"
      style="cursor: pointer"
    >
      <span class="a-label">未闭环 {{ data.issues_open }} 条</span>
      <span class="a-sub">
        其中超时 {{ data.issues_overdue }} 条<span v-if="data.issues_overdue > 0"> · 需要今天处理</span>
      </span>
      <span class="a-go">去处理 →</span>
    </div>

    <div class="row-between" style="margin-bottom: 12px">
      <span class="muted">全矿安全运行快照</span>
      <span class="muted num">{{ refreshedAt ? '数据截至 ' + refreshedAt : '' }}</span>
    </div>

    <div class="kpi-row">
      <div class="kpi">
        <div class="k-label">已发布规程</div>
        <div class="k-value">{{ data?.docs ?? 0 }}</div>
        <div class="k-note">共 {{ data?.chunks ?? 0 }} 条可检索条款</div>
      </div>
      <div class="kpi">
        <div class="k-label">今日问答</div>
        <div class="k-value">{{ data?.qa_today ?? 0 }}</div>
        <div class="k-note">累计 {{ data?.qa_total ?? 0 }} 次 · 兜底 {{ pct(data?.qa_fallback_rate) }}</div>
      </div>
      <div class="kpi">
        <div class="k-label">未闭环问题</div>
        <div class="k-value" :style="data?.issues_overdue ? { color: 'var(--seal)' } : {}">
          {{ data?.issues_open ?? 0 }}
        </div>
        <div class="k-note">其中超时 {{ data?.issues_overdue ?? 0 }} 条</div>
      </div>
    </div>

    <div class="panel" style="margin-top: 16px">
      <h2 class="panel-title">培训与宣贯闭环</h2>
      <div v-for="m in metrics" :key="m.key" class="metric">
        <div class="metric-head">
          <span class="metric-name">{{ m.name }}</span>
          <span class="metric-value">{{ m.value }}</span>
          <span class="metric-note">{{ m.note }}</span>
        </div>
        <div class="metric-scale">
          <i
            v-for="(on, i) in ticks(m.raw)"
            :key="i"
            :class="{ on, alert: on && m.raw < 0.6 }"
          ></i>
        </div>
      </div>
      <div class="muted" style="margin-top: 10px">
        刻度向左为未达标（低于 60% 标朱红），向右为达标。
      </div>
    </div>

    <div class="panel" style="margin-top: 16px">
      <h2 class="panel-title">近 14 天问题上报 / 闭环</h2>
      <div v-if="trend.daily.length" class="trend">
        <svg :viewBox="`0 0 ${trend.w} ${trend.h}`" class="trend-svg">
          <line :x1="trend.pad" :y1="trend.h - trend.pad" :x2="trend.w - trend.pad" :y2="trend.h - trend.pad" stroke="#d8cdb6" />
          <line :x1="trend.pad" :y1="trend.pad" :x2="trend.pad" :y2="trend.h - trend.pad" stroke="#d8cdb6" />
          <path :d="trend.reported" fill="none" stroke="#a5311f" stroke-width="2" />
          <path :d="trend.closed" fill="none" stroke="#47624b" stroke-width="2" stroke-dasharray="4 3" />
          <circle v-for="(d, i) in trend.daily" :key="'r' + i" :cx="trend.pad + i * trend.step" :cy="trend.y(d.reported)" r="2.5" fill="#a5311f">
            <title>{{ d.date }} 上报 {{ d.reported }}</title>
          </circle>
          <circle v-for="(d, i) in trend.daily" :key="'c' + i" :cx="trend.pad + i * trend.step" :cy="trend.y(d.closed)" r="2.5" fill="#47624b">
            <title>{{ d.date }} 闭环 {{ d.closed }}</title>
          </circle>
        </svg>
        <div class="trend-x">
          <span v-for="l in trend.labels" :key="l.text" :style="{ left: (l.x / trend.w) * 100 + '%' }">{{ l.text }}</span>
        </div>
        <div class="trend-legend">
          <span><i style="background: #a5311f"></i>上报</span>
          <span><i style="background: #47624b"></i>闭环</span>
          <span class="muted">峰值 {{ trend.max }} 条/天</span>
        </div>
      </div>
      <div v-else class="muted">暂无问题数据</div>
    </div>

    <div class="panel" style="margin-top: 16px">
      <h2 class="panel-title">按岗位考试情况</h2>
      <el-table :data="data?.exam_by_post || []" size="small">
        <el-table-column prop="post" label="岗位" min-width="140" />
        <el-table-column prop="submitted" label="交卷" width="80" />
        <el-table-column prop="passed" label="通过" width="80" />
        <el-table-column label="通过率" width="90">
          <template #default="{ row }">
            {{ row.submitted ? Math.round((row.passed / row.submitted) * 100) + '%' : '—' }}
          </template>
        </el-table-column>
      </el-table>
      <div v-if="!(data?.exam_by_post || []).length" class="muted">暂无考试数据</div>
    </div>

    <div class="panel" style="margin-top: 16px">
      <h2 class="panel-title">区队问题分布</h2>
      <el-table :data="issues?.by_dept || []" size="small">
        <el-table-column prop="dept" label="区队/部门" min-width="140" />
        <el-table-column prop="total" label="上报" width="80" />
        <el-table-column prop="open" label="未闭环" width="90">
          <template #default="{ row }">
            <span :style="{ color: row.open > 0 ? '#a5311f' : '#47624b' }">{{ row.open }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="closed" label="已闭环" width="90" />
        <el-table-column label="闭环率" width="90">
          <template #default="{ row }">{{ row.total ? Math.round((row.closed / row.total) * 100) + '%' : '—' }}</template>
        </el-table-column>
      </el-table>
      <div v-if="!(issues?.by_dept || []).length" class="muted">暂无问题数据</div>
    </div>

    <div class="panel" style="margin-top: 16px">
      <h2 class="panel-title">区队学习情况</h2>
      <el-table :data="learn?.by_dept || []" size="small">
        <el-table-column prop="group" label="区队/部门" min-width="140" />
        <el-table-column prop="users" label="人数" width="80" />
        <el-table-column prop="completed" label="完成人次" width="100" />
        <el-table-column prop="hours" label="学时" width="80" />
      </el-table>
      <div v-if="!(learn?.by_dept || []).length" class="muted">暂无学习记录</div>
    </div>

    <div class="panel" style="margin-top: 16px">
      <h2 class="panel-title">按岗位学习情况</h2>
      <el-table :data="learn?.by_post || []" size="small">
        <el-table-column prop="group" label="岗位" min-width="140" />
        <el-table-column prop="users" label="人数" width="80" />
        <el-table-column prop="completed" label="完成人次" width="100" />
        <el-table-column prop="hours" label="学时" width="80" />
      </el-table>
      <div v-if="!(learn?.by_post || []).length" class="muted">暂无学习记录</div>
    </div>

    <div class="panel" style="margin-top: 16px">
      <h2 class="panel-title">薄弱点 Top 5（错题最多）</h2>
      <div v-for="(w, i) in wrong?.rows || []" :key="w.question_id" class="weak-row">
        <span class="weak-idx">{{ i + 1 }}</span>
        <span class="weak-stem">{{ w.stem }}</span>
        <span class="muted">{{ w.job || '通用' }} · 错 {{ w.times }} 次 / {{ w.users }} 人</span>
      </div>
      <div v-if="!(wrong?.rows || []).length" class="muted">暂无错题数据</div>
    </div>

    <div class="panel" style="margin-top: 16px">
      <h2 class="panel-title">口径说明</h2>
      <dl class="kv">
        <dt>学习完成率</dt>
        <dd>已完成学习记录 ÷（在册员工人数 × 已发布学习条目）</dd>
        <dt>考试通过率</dt>
        <dd>通过人数 ÷ 已交卷人数，补考按最新一次成绩计；只统计一线员工</dd>
        <dt>宣贯签收率</dt>
        <dd>已签收人次 ÷ 已发布宣贯应签收人次；只统计一线员工</dd>
        <dt>统计范围</dt>
        <dd>管理员、安全科、培训员、区队长的账号不计入完成率与签收率，避免测试/预览数据污染指标</dd>
      </dl>
    </div>
  </div>
</template>

<style scoped>
.trend-svg {
  width: 100%;
  height: 150px;
}
.trend-x {
  position: relative;
  height: 18px;
  font-size: 11px;
  color: #8a8172;
}
.trend-x span {
  position: absolute;
  transform: translateX(-50%);
  white-space: nowrap;
}
.trend-legend {
  display: flex;
  gap: 16px;
  align-items: center;
  font-size: 12px;
  color: #4b4438;
  margin-top: 4px;
}
.trend-legend i {
  display: inline-block;
  width: 10px;
  height: 2px;
  margin-right: 4px;
  vertical-align: middle;
}
.weak-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 0;
  border-bottom: 1px dashed #e5ded0;
  font-size: 13px;
}
.weak-idx {
  width: 20px;
  height: 20px;
  border: 1px solid #a5311f;
  color: #a5311f;
  text-align: center;
  line-height: 18px;
  font-size: 12px;
  flex: 0 0 20px;
}
.weak-stem {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
