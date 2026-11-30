<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, getUser } from '../../shared/http'

const router = useRouter()
const user = ref(getUser() || {})
const pendingAck = ref(0)
const papers = ref(0)
const recent = ref([])
const culture = ref([])
const risks = ref([])
const summary = ref(null)
const loading = ref(true)

// 头部说的是“几件事要办”，不是场次：考试 5 场也只是 1 件事。
const todoKinds = computed(() => (papers.value > 0 ? 1 : 0) + (pendingAck.value > 0 ? 1 : 0))

const presets = [
  { label: '瓦斯超限怎么办', q: '瓦斯浓度达到1.5%时怎么办？' },
  { label: '停风了怎么办', q: '停风时怎么处理？' },
  { label: '透水征兆有哪些', q: '出现透水征兆怎么办？' },
  { label: '敲帮问顶怎么做', q: '敲帮问顶应该怎么做？' },
]

onMounted(async () => {
  try {
    const [mine, examList, logs, cultureArticles, cultureCards, riskList, sum] = await Promise.all([
      api.get('/api/v1/broadcast/mine', { pending: true }),
      api.get('/api/v1/exam/papers', { page_size: 5 }),
      api.get('/api/v1/qa/logs', { page_size: 3 }),
      api.get('/api/v1/culture', { kind: 'article' }).catch(() => ({ items: [] })),
      api.get('/api/v1/culture', { kind: 'culture' }).catch(() => ({ items: [] })),
      api.get('/api/risks').catch(() => ({ items: [] })),
      api.get('/api/employee/summary').catch(() => null),
    ])
    pendingAck.value = (mine || []).length
    papers.value = (examList.list || []).length
    recent.value = (logs.list || []).slice(0, 3)
    summary.value = sum
    const all = (riskList && riskList.items) || []
    const post = String(user.value.post || '')
    const matched = all.filter((r) => !post || !r.job || r.job === '通用' || post.includes(r.job))
    risks.value = (matched.length ? matched : all).slice(0, 2)
    // 六（1）：首页主动推送安全文化——寄语/光荣榜/案例各取前几条
    culture.value = [...((cultureCards.items) || []), ...((cultureArticles.items) || [])]
      .map((it) => ({
        ...it,
        summary: it.summary || (Array.isArray(it.body) ? it.body[0] : it.body) || '',
      }))
      .slice(0, 3)
  } catch (e) {
    console.warn(e.message)
  } finally {
    loading.value = false
  }
})

function ask(q) {
  router.push({ path: '/ask', query: q ? { q } : {} })
}
</script>

<template>
  <div class="page">
    <header class="lt-hero">
      <h1 class="lt-name">{{ user.name || '安全员' }}，欢迎回来</h1>
      <p class="lt-meta">
        {{ user.dept_name || '矿部' }} · {{ user.post || '员工' }}
      </p>
    </header>

    <div class="pad">
      <button class="lt-btn lt-primary" @click="ask()">
        问规程<span class="lt-sub">点一下就能问</span>
      </button>

      <div class="lt-card">
        <div class="lt-card-head">
          <span class="lt-tag">今天要做</span>
          <span class="lt-count">{{ loading ? '统计中…' : todoKinds + ' 件' }}</span>
        </div>

        <button v-if="papers" class="lt-todo" @click="router.push('/exams')">
          <span class="lt-todo-main">参加考试</span>
          <span class="lt-todo-side">可考 {{ papers }} 场 →</span>
        </button>
        <button v-if="pendingAck" class="lt-todo" @click="router.push('/broadcasts')">
          <span class="lt-todo-main">宣贯签收</span>
          <span class="lt-todo-side">{{ pendingAck }} 条待签收 →</span>
        </button>
        <div v-if="!papers && !pendingAck && !loading" class="lt-empty">
          今天没有待办，可以查条款
        </div>
      </div>

      <div v-if="summary" class="lt-card lt-learn">
        <div class="lt-card-head">
          <span class="lt-tag">我的学习</span>
          <button class="lt-more" @click="router.push('/learn')">去学习 →</button>
        </div>
        <div class="lt-learn-row">
          <div class="lt-learn-num">
            <b>{{ summary.hours || 0 }}</b><span>/{{ summary.targetHours || 72 }} 学时</span>
          </div>
          <div class="lt-learn-num"><b>{{ summary.readCount || 0 }}</b><span>已学内容</span></div>
          <div class="lt-learn-num"><b>{{ summary.quiz?.attempts || 0 }}</b><span>答题次数</span></div>
          <div class="lt-learn-num"><b>{{ summary.issue?.pending || 0 }}</b><span>待办问题</span></div>
        </div>
        <div class="lt-learn-bar">
          <span :style="{ width: Math.min(100, Math.round(((summary.hours || 0) / (summary.targetHours || 72)) * 100)) + '%' }"></span>
        </div>
        <div class="muted" style="margin-top: 6px; font-size: 12px">
          {{ summary.qualified ? '学时已达标' : '学时统计只算已完成的学习条目' }}
        </div>
      </div>

      <div class="lt-quick">
        <button class="lt-quick-item" @click="router.push('/issues/new')">报隐患</button>
        <button class="lt-quick-item" @click="router.push('/learn')">学规程</button>
        <button class="lt-quick-item" @click="router.push('/practice')">练题</button>
        <button class="lt-quick-item" @click="router.push('/broadcasts')">宣贯</button>
      </div>

      <button class="lt-btn lt-media" style="margin-top: 12px" @click="router.push('/media')">
        看视频<span class="lt-sub">操作示范、事故案例</span>
      </button>

      <div v-if="risks.length" class="lt-card">
        <div class="lt-card-head">
          <span class="lt-tag">本岗位必知</span>
          <button class="lt-more" @click="router.push('/risks')">全部 →</button>
        </div>
        <button v-for="r in risks" :key="r.id" class="lt-todo" @click="router.push('/risks')">
          <span class="lt-todo-main">{{ r.title }}</span>
          <span class="lt-todo-side">{{ r.level ? '风险 ' + r.level : '一般' }} →</span>
        </button>
      </div>

      <div class="lt-culture">
        <div class="row-between">
          <div class="lt-sec" style="margin: 0">安全文化</div>
          <button class="lt-more" @click="router.push('/culture')">全部 →</button>
        </div>
        <button v-for="it in culture" :key="it.id" class="lt-culture-row" @click="router.push(`/culture/${it.id}`)">
          <span class="lt-culture-tag">{{ it.tag || it.cat }}</span>
          <span class="lt-culture-main">
            <span class="lt-culture-title">{{ it.title }}</span>
            <span v-if="it.summary" class="lt-culture-sum">{{ it.summary }}</span>
          </span>
        </button>
        <div v-if="!culture.length && !loading" class="lt-empty">还没有文化内容，等管理员在后台发布</div>
      </div>

      <div class="lt-sec">常问的（点一下就行）</div>      <div class="lt-chips">
        <button v-for="p in presets" :key="p.label" class="lt-chip" @click="ask(p.q)">
          {{ p.label }}
        </button>
      </div>

      <div v-if="recent.length" class="lt-recent">
        <div class="lt-sec">上次问过</div>
        <button v-for="log in recent" :key="log.id" class="lt-recent-row" @click="ask(log.question)">
          <span class="lt-recent-q">{{ log.question }}</span>
          <span class="lt-recent-go">再问 →</span>
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.page {
  padding-bottom: 92px; /* 给固定 tabbar 留安全区，避免最后一行被压住 */
}
.lt-hero {
  background: var(--ink);
  color: var(--paper-2);
  padding: 26px 18px 30px;
}
.lt-name {
  font-family: var(--font-serif);
  font-size: clamp(26px, 7vw, 32px);
  margin: 0 0 8px;
  letter-spacing: 0.02em;
}
.lt-meta {
  margin: 0;
  font-size: 17px;
  line-height: 1.6;
  opacity: 0.75;
}

.lt-learn-row {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  margin-top: 10px;
}
.lt-learn-num {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.lt-learn-num b {
  font-size: 24px;
  font-family: var(--font-serif);
  color: var(--ink);
  line-height: 1.2;
}
.lt-learn-num span {
  font-size: 12px;
  color: var(--ink-3);
}
.lt-learn-bar {
  height: 6px;
  background: var(--rule);
  margin-top: 10px;
}
.lt-learn-bar span {
  display: block;
  height: 100%;
  background: var(--seal);
}

.lt-quick {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
  margin-top: 8px;
}
.lt-quick-item {
  min-height: 52px;
  padding: 8px 10px;
  border: 2px solid var(--ink);
  border-radius: 4px;
  background: var(--sheet);
  color: var(--ink);
  font-family: var(--font-serif);
  font-size: 20px;
  font-weight: 700;
  cursor: pointer;
}
.lt-quick-item:active {
  background: var(--ink);
  color: var(--paper-2);
}
.lt-media {
  min-height: 56px;
}

.lt-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  width: 100%;
  min-height: 64px;
  padding: 10px 16px;
  border: 2px solid var(--ink);
  border-radius: 4px;
  background: var(--sheet);
  color: var(--ink);
  font-size: 24px;
  font-weight: 700;
  letter-spacing: 0.04em;
}
.lt-btn:active {
  transform: translateY(1px);
}
.lt-primary {
  background: var(--seal);
  border-color: var(--seal);
  color: #fbf6ec;
  margin-bottom: 14px;
}
.lt-sub {
  font-size: 16px;
  font-weight: 400;
  opacity: 0.85;
}

.lt-row {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
  margin-bottom: 16px;
}
.lt-row .lt-learn-row {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  margin-top: 10px;
}
.lt-learn-num {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.lt-learn-num b {
  font-size: 24px;
  font-family: var(--font-serif);
  color: var(--ink);
  line-height: 1.2;
}
.lt-learn-num span {
  font-size: 12px;
  color: var(--ink-3);
}
.lt-learn-bar {
  height: 6px;
  background: var(--rule);
  margin-top: 10px;
}
.lt-learn-bar span {
  display: block;
  height: 100%;
  background: var(--seal);
}

.lt-quick {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
  margin-top: 8px;
}
.lt-quick-item {
  min-height: 52px;
  padding: 8px 10px;
  border: 2px solid var(--ink);
  border-radius: 4px;
  background: var(--sheet);
  color: var(--ink);
  font-family: var(--font-serif);
  font-size: 20px;
  font-weight: 700;
  cursor: pointer;
}
.lt-quick-item:active {
  background: var(--ink);
  color: var(--paper-2);
}
.lt-media {
  min-height: 56px;
}

.lt-btn {
  min-height: 58px;
  font-size: 21px;
}

.lt-card {
  border: 2px solid var(--ink);
  border-radius: 4px;
  background: var(--sheet);
  padding: 16px;
  margin-bottom: 20px;
}
.lt-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}
.lt-tag {
  border: 2px solid var(--seal);
  color: var(--seal);
  font-size: 15px;
  letter-spacing: 0.15em;
  padding: 2px 8px;
}
.lt-count {
  font-size: 16px;
  color: var(--ink-3);
  font-variant-numeric: tabular-nums;
}
.lt-todo {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  min-height: 60px;
  padding: 6px 2px;
  background: transparent;
  border: 0;
  border-top: 1px solid var(--rule);
  font-size: 21px;
  color: var(--ink);
  text-align: left;
}
.lt-todo-main {
  font-weight: 600;
}
.lt-todo-side {
  font-size: 17px;
  color: var(--seal);
}
.lt-empty {
  font-size: 18px;
  color: var(--ink-3);
  padding: 6px 0;
}

.lt-sec {
  font-size: 17px;
  color: var(--ink-2);
  letter-spacing: 0.08em;
  margin-bottom: 12px;
}
.lt-chips {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}
.lt-chip {
  min-height: 60px;
  padding: 12px;
  border: 2px solid var(--rule-strong);
  border-radius: 4px;
  background: var(--sheet);
  color: var(--ink);
  font-size: 19px;
  line-height: 1.4;
  text-align: center;
}
.lt-chip:active {
  border-color: var(--seal);
  color: var(--seal);
}

.lt-recent {
  margin-top: 24px;
}.lt-recent-row {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  min-height: 58px;
  padding: 8px 2px;
  border: 0;
  border-top: 1px solid var(--rule);
  background: transparent;
  text-align: left;
  color: var(--ink);
}
.lt-recent-q {  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 18px;
}
.lt-recent-go {
  flex: 0 0 auto;
  font-size: 17px;
  color: var(--seal);
}
.lt-culture {
  margin-bottom: 24px;
}
.lt-more {
  border: 0;
  background: transparent;
  color: var(--seal);
  font-size: 17px;
  padding: 4px 0;
}
.lt-culture-row {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  width: 100%;
  min-height: 64px;
  padding: 12px 2px;
  border: 0;
  border-top: 1px solid var(--rule);
  background: transparent;
  text-align: left;
  color: var(--ink);
}
.lt-culture-tag {
  flex: 0 0 auto;
  margin-top: 2px;
  padding: 2px 8px;
  border: 2px solid var(--seal);
  color: var(--seal);
  font-size: 14px;
  letter-spacing: 0.08em;
}
.lt-culture-main {
  flex: 1;
  min-width: 0;
}
.lt-culture-title {
  display: block;
  font-size: 19px;
  font-weight: 600;
  line-height: 1.4;
}
.lt-culture-sum {
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  display: block;
  margin-top: 4px;
  font-size: 16px;
  color: var(--ink-3);
  line-height: 1.5;
  overflow: hidden;
  text-overflow: ellipsis;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
}
</style>
