<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { showToast } from 'vant'
import { api } from '../../shared/http'
import { optionText } from '../../shared/format'

const router = useRouter()
const letters = 'ABCDEF'
const jobs = ref([])
const job = ref('全部')
const keyword = ref('')
const list = ref([])
const loading = ref(true)
const open = ref({})

const filtered = computed(() => {
  const kw = keyword.value.trim()
  if (!kw) return list.value
  return list.value.filter((q) => (q.q + (q.c || '')).includes(kw))
})

onMounted(async () => {
  try {
    const r = await api.get('/api/options')
    jobs.value = (r.jobs || []).filter(Boolean)
  } catch {
    jobs.value = []
  }
  await load()
})

async function load() {
  loading.value = true
  open.value = {}
  try {
    const r = await api.get('/api/questions', {
      all: 1,
      job: job.value === '全部' ? '' : job.value,
    })
    list.value = (r.items || []).map((q) => ({ ...q, options: (q.o || []).map(optionText) }))
  } catch (e) {
    showToast(e.message)
  } finally {
    loading.value = false
  }
}

function toggle(q) {
  open.value = { ...open.value, [q.id]: !open.value[q.id] }
}
</script>

<template>
  <div class="app-shell">
    <van-nav-bar title="题库浏览" left-arrow @click-left="$router.back()" />
    <div class="page pad">
      <div class="muted" style="margin-bottom: 8px">按岗位看题和答案，点开一题看解析；练题请用「练题」</div>

      <van-search v-model="keyword" placeholder="搜题干或分类" shape="round" style="padding: 0 0 8px" />

      <div class="row" style="flex-wrap: wrap; gap: 8px; margin-bottom: 12px">
        <van-tag
          v-for="j in ['全部', ...jobs]"
          :key="j"
          :type="job === j ? 'primary' : 'default'"
          size="large"
          style="cursor: pointer"
          @click="job = j; load()"
        >
          {{ j }}
        </van-tag>
      </div>

      <van-empty v-if="!loading && !filtered.length" description="这个岗位还没有题目" />

      <div v-for="(q, i) in filtered" :key="q.id" class="card" style="cursor: pointer" @click="toggle(q)">
        <div class="row-between">
          <strong style="flex: 1; min-width: 0">{{ i + 1 }}. {{ q.q }}</strong>
          <span class="muted" style="margin-left: 8px">{{ open[q.id] ? '收起' : '看答案' }}</span>
        </div>
        <div class="muted" style="margin-top: 6px">
          {{ q.job || '通用' }}<span v-if="q.c"> · {{ q.c }}</span>
        </div>
        <div
          v-for="(opt, oi) in q.options"
          :key="oi"
          :style="{
            marginTop: '8px',
            color: open[q.id] && oi === Number(q.a) ? 'var(--moss)' : '',
          }"
        >
          {{ letters[oi] }}. {{ opt }}
          <span v-if="open[q.id] && oi === Number(q.a)" style="margin-left: 6px">✓</span>
        </div>
        <div v-if="open[q.id] && q.e" class="muted" style="margin-top: 8px">解析：{{ q.e }}</div>
      </div>
    </div>
  </div>
</template>
