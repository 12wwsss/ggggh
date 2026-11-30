<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { showToast } from 'vant'
import { api } from '../../shared/http'

const router = useRouter()
const letters = 'ABCDEF'
const list = ref([])
const loading = ref(true)
const stage = ref('list') // list | play
const current = ref(null)
const choice = ref(-1)
const result = ref(null)
const busy = ref(false)
const doneMap = ref({})

const doneCount = computed(() => Object.keys(doneMap.value).length)
const correctCount = computed(() => Object.values(doneMap.value).filter(Boolean).length)

onMounted(load)

async function load() {
  loading.value = true
  try {
    const [data, drills] = await Promise.all([
      api.get('/api/v1/drills', { page_size: 100 }),
      api.get('/api/drills').catch(() => null),
    ])
    list.value = data.list || []
    const map = {}
    for (const it of drills?.items || []) {
      if (it.done !== undefined) map[it.id] = it.done
    }
    doneMap.value = map
  } catch (e) {
    showToast(e.message)
  } finally {
    loading.value = false
  }
}

function play(item) {
  current.value = item
  choice.value = -1
  result.value = null
  stage.value = 'play'
}

async function submit() {
  if (choice.value < 0) {
    showToast('先选一个你认为的情况')
    return
  }
  busy.value = true
  try {
    const res = await api.post(`/api/v1/drills/${current.value.id}/answer`, { choice: choice.value })
    result.value = res
    doneMap.value = { ...doneMap.value, [current.value.id]: res.correct }
  } catch (e) {
    showToast(e.message)
  } finally {
    busy.value = false
  }
}

function backToList() {
  stage.value = 'list'
  current.value = null
  result.value = null
}
</script>

<template>
  <div class="app-shell">
    <van-nav-bar :title="stage === 'play' ? '辨识训练' : '隐患辨识训练'" left-arrow @click-left="stage === 'play' ? backToList() : router.back()" />

    <div class="page pad">
      <template v-if="stage === 'list'">
        <div class="card">
          <div class="row-between">
            <strong>看图找隐患</strong>
            <span class="muted">{{ doneCount }} / {{ list.length }} 已练</span>
          </div>
          <div class="muted" style="margin-top: 6px">
            答对 {{ correctCount }} 道 · 一张照片是现场还是摆拍，先看再答
          </div>
        </div>

        <van-empty v-if="!loading && !list.length" description="还没有训练题，等管理员上传" />
        <div v-for="it in list" :key="it.id" class="card drill-card" @click="play(it)">
          <img :src="it.image_url" alt="现场照片" class="drill-img" />
          <div class="drill-body">
            <div class="row-between">
              <strong>{{ it.title }}</strong>
              <van-tag v-if="doneMap[it.id] === true" type="success">答对</van-tag>
              <van-tag v-else-if="doneMap[it.id] === false" type="warning">答错</van-tag>
            </div>
            <div class="muted" style="margin-top: 6px">
              {{ it.post || '全员' }} · {{ { low: '一般', normal: '较重', high: '重大' }[it.level] || it.level }}
            </div>
          </div>
        </div>
      </template>

      <template v-else-if="current">
        <img :src="current.image_url" alt="现场照片" class="drill-big" />
        <div class="card">
          <strong>{{ current.title }}</strong>
          <div class="muted" style="margin-top: 6px">先看照片，再选最符合的判断</div>
        </div>

        <div
          v-for="(opt, i) in current.options"
          :key="i"
          class="card option"
          :class="{
            picked: choice === i,
            right: result && i === result.answer,
            wrong: result && choice === i && !result.correct,
          }"
          @click="!result && (choice = i)"
        >
          <b>{{ letters[i] }}.</b> {{ opt }}
        </div>

        <div v-if="result" class="card" :style="result.correct ? 'border-color: var(--moss)' : 'border-color: var(--seal)'">
          <strong :style="{ color: result.correct ? 'var(--moss)' : 'var(--seal)' }">
            {{ result.correct ? '答对了' : '答错了' }}
          </strong>
          <div class="muted" style="margin-top: 6px">正确答案：{{ letters[result.answer] }}</div>
          <div v-if="result.analysis" style="margin-top: 8px; line-height: 1.8">{{ result.analysis }}</div>
        </div>

        <van-button v-if="!result" block type="primary" style="margin-top: 12px" :loading="busy" @click="submit">
          提交判断
        </van-button>
        <div v-else class="row" style="gap: 8px; margin-top: 12px">
          <van-button block type="primary" @click="backToList">继续练</van-button>
        </div>
      </template>
    </div>
  </div>
</template>

<style scoped>
.drill-card {
  display: flex;
  gap: 12px;
  padding: 12px;
  cursor: pointer;
}
.drill-img {
  width: 96px;
  height: 72px;
  object-fit: cover;
  border: 1px solid var(--rule);
  flex: 0 0 96px;
}
.drill-body {
  flex: 1;
  min-width: 0;
}
.drill-big {
  width: 100%;
  max-height: 320px;
  object-fit: contain;
  background: var(--ink);
  border: 1px solid var(--rule);
  margin-bottom: 12px;
}
.option {
  cursor: pointer;
}
.option.picked {
  border-color: var(--seal);
  background: var(--seal-tint);
}
.option.right {
  border-color: var(--moss);
  background: #eef3ea;
}
.option.wrong {
  border-color: var(--seal);
  background: #fbeeea;
}
</style>
