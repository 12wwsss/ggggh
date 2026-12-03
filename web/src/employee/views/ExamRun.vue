<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { showDialog, showToast } from 'vant'
import { api } from '../../shared/http'
import { fmtDate, optionText } from '../../shared/format'

const route = useRoute()
const router = useRouter()

const paper = ref(null)
const questions = ref([])
const answers = ref({})
const remain = ref(0)
const result = ref(null)
const attempts = ref([])
const busy = ref(false)
const started = ref(false)
let timer = null

const timeText = computed(() => {
  const s = Math.max(0, remain.value)
  const m = Math.floor(s / 60)
  return `${String(m).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`
})

function letterOf(option, index) {
  const m = /^([A-Za-z])[.、)．]/.exec(option || '')
  return m ? m[1].toUpperCase() : String.fromCharCode(65 + index)
}

onMounted(async () => {
  try {
    // ?view=1：只看成绩，不占用新的考试次数
    if (route.query.view) {
      await loadRecord()
      return
    }
    const data = await api.post(`/api/v1/exam/papers/${route.params.id}/start`)
    paper.value = data.paper
    questions.value = (data.questions || []).map((q) => ({ ...q, options: (q.options || []).map(optionText) }))
    remain.value = data.remaining_second || 0
    started.value = true
    const record = data.record
    if (data.submitted || (record && record.status !== 'in_progress')) {
      // 已交卷：展示成绩与答案，供复习
      result.value = {
        score: record.score,
        passed: record.passed,
        total_score: paper.value.total_score,
        answers: record.answers || {},
        questions: questions.value,
        max_attempts: data.max_attempts,
        used_attempts: data.used_attempts,
        remaining_attempts: data.remaining_attempts,
        review: true,
      }
      return
    }
    timer = setInterval(() => {
      remain.value -= 1
      if (remain.value <= 0) {
        clearInterval(timer)
        autoSubmit()
      }
    }, 1000)
  } catch (e) {
    // 次数用完 / 已交卷：自动按“查看成绩”处理，不要弹错退回
    if (/次数|已交卷/.test(e.message || '')) {
      try {
        await loadRecord()
        return
      } catch {
        /* 没有记录就按原错误处理 */
      }
    }
    showToast(e.message)
    router.back()
  }
})

// 拉取成绩与答案（不消耗次数）；attemptNo 为空表示最近一次
async function loadRecord(attemptNo) {
  const q = attemptNo ? `?attempt=${attemptNo}` : ''
  const data = await api.get(`/api/v1/exam/papers/${route.params.id}/record${q}`)
  paper.value = data.paper
  questions.value = (data.questions || []).map((q) => ({ ...q, options: (q.options || []).map(optionText) }))
  attempts.value = data.attempts || []
  result.value = {
    score: data.record.score,
    passed: data.record.passed,
    attempt_no: data.record.attempt_no,
    total_score: data.paper.total_score,
    answers: data.record.answers || {},
    questions: questions.value,
    max_attempts: data.max_attempts,
    used_attempts: data.used_attempts,
    remaining_attempts: data.remaining_attempts,
    review: true,
  }
}

onBeforeUnmount(() => timer && clearInterval(timer))

// 再考一次：回到不带 view 的答题页，start 会按次数生成新的记录
function again() {
  window.location.href = `/exams/${route.params.id}/run`
}

async function autoSubmit() {
  showToast('考试时间到，自动交卷')
  await submit(true)
}

async function submit(auto = false) {
  if (busy.value || result.value) return
  if (!auto) {
    const answered = Object.keys(answers.value).length
    if (answered < questions.value.length) {
      try {
        await showDialog({ title: '还有题目未作答', message: `已答 ${answered}/${questions.value.length}，确定交卷？` })
      } catch {
        return
      }
    }
  }
  busy.value = true
  try {
    const res = await api.post(`/api/v1/exam/papers/${route.params.id}/submit`, {
      answers: answers.value,
    })
    clearInterval(timer)
    showToast(res.passed ? '已通过' : '未通过')
    // 交卷后用成绩接口取正确答案、解析与历次成绩（不要用 start，否则会立刻开下一次）
    try {
      await loadRecord()
    } catch {
      result.value = { ...res, review: false }
    }
  } catch (e) {
    showToast(e.message)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="app-shell">
    <van-nav-bar :title="paper ? paper.title : '在线考试'" left-arrow @click-left="$router.back()" />
    <van-notice-bar
      v-if="started && !result"
      left-icon="clock-o"
      :text="`剩余时间 ${timeText}，时间到自动交卷`"
      color="#b45309"
      background="#fff7ed"
    />

    <div class="page pad">
      <div v-if="result" class="card">
        <div class="row-between">
          <strong style="font-size: 18px">{{ result.score }} 分</strong>
          <van-tag :type="result.passed ? 'success' : 'danger'">{{ result.passed ? '通过' : '未通过' }}</van-tag>
        </div>
        <div class="muted" style="margin-top: 6px">满分 {{ result.total_score }} 分，成绩已记录</div>
        <div v-if="result.attempt_no" class="muted" style="margin-top: 6px">第 {{ result.attempt_no }} 次考试</div>
        <div v-if="result.max_attempts" class="muted" style="margin-top: 6px">
          可考 {{ result.max_attempts }} 次 · 已考 {{ result.used_attempts }} 次 ·
          剩余 {{ result.remaining_attempts }} 次
        </div>
        <div style="margin-top: 12px">
          <van-button v-if="result.remaining_attempts > 0" type="primary" block @click="again">再考一次</van-button>
          <van-button block :style="result.remaining_attempts > 0 ? 'margin-top: 8px' : ''" @click="router.replace('/exams')">
            返回考试列表
          </van-button>
        </div>
      </div>

      <div v-if="attempts.length > 1" class="card" style="margin-top: 12px">
        <div class="muted">历次成绩（点一次看当次答案）</div>
        <div
          v-for="a in attempts"
          :key="a.id"
          class="row-between"
          :style="{ marginTop: '8px', cursor: 'pointer' }"
          @click="loadRecord(a.attempt_no)"
        >
          <span>第 {{ a.attempt_no }} 次 · {{ fmtDate(a.submitted_at || a.started_at, true) }}</span>
          <span>
            <van-tag v-if="a.status === 'in_progress'" type="primary">进行中</van-tag>
            <van-tag v-else :type="a.passed ? 'success' : 'warning'">{{ a.score }} 分</van-tag>
          </span>
        </div>
      </div>

      <template v-if="result && result.review">
        <div class="muted" style="margin: 14px 0 4px">答案与解析</div>
        <div v-for="(q, qi) in result.questions" :key="q.id" class="card">
          <div><strong>{{ qi + 1 }}. {{ q.stem }}</strong></div>
          <div class="muted" style="margin-top: 4px">
            我的答案：{{ result.answers[q.id] || '未作答' }} · 正确答案：{{ q.answer }}
          </div>
          <div
            v-for="(opt, oi) in q.options"
            :key="oi"
            :style="{
              marginTop: '6px',
              color:
                letterOf(opt, oi) === q.answer
                  ? '#47624b'
                  : letterOf(opt, oi) === result.answers[q.id]
                    ? '#a5311f'
                    : '',
            }"
          >
            {{ opt }}
          </div>
          <div v-if="q.analysis" class="muted" style="margin-top: 6px">解析：{{ q.analysis }}</div>
        </div>
      </template>

      <template v-if="!result">
        <div v-for="(q, qi) in questions" :key="q.id" class="card">
          <div><strong>{{ qi + 1 }}. {{ q.stem }}</strong></div>
          <van-radio-group v-model="answers[q.id]" style="margin-top: 10px">
            <van-cell
              v-for="(opt, oi) in q.options"
              :key="oi"
              clickable
              @click="answers[q.id] = letterOf(opt, oi)"
            >
              <template #title>
                <div class="row">
                  <van-radio :name="letterOf(opt, oi)" />
                  <span>{{ opt }}</span>
                </div>
              </template>
            </van-cell>
          </van-radio-group>
        </div>
        <div v-if="questions.length" style="margin: 16px 0">
          <van-button block type="primary" :loading="busy" @click="submit(false)">交卷</van-button>
        </div>
      </template>
    </div>
  </div>
</template>
