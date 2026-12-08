<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api } from '../../shared/http'
import { fmtTime } from '../../shared/format'

const STATUS = { draft: '草稿', published: '已发布', archived: '已下架' }
const KIND_FILTER = { article: '图文', culture: '安全文化', notice: '宣贯解读' }

// 内容类型直接对应矿上实际在发的几类稿子，内部再映射到 kind/cat/tag，业务人员不用理解这些字段。
const TYPES = [
  { key: 'case', label: '事故案例', kind: 'article', cat: '案例', tag: '案例', ask: '这起事故的主要原因是什么？' },
  { key: 'card', label: '知识卡', kind: 'article', cat: '知识卡', tag: '知识卡', ask: '这张知识卡的关键步骤是什么？' },
  { key: 'rule', label: '规程解读', kind: 'notice', cat: '规程宣贯', tag: '宣贯解读', ask: '这条制度的关键要求是什么？' },
  { key: 'month', label: '安全月活动', kind: 'culture', cat: '安全月', tag: '安全月', ask: '这次安全月活动要做什么？' },
  { key: 'honor', label: '光荣榜', kind: 'culture', cat: '光荣榜', tag: '光荣榜', ask: '这次表彰的是谁、做了什么？' },
  { key: 'words', label: '领导寄语', kind: 'culture', cat: '寄语', tag: '寄语', ask: '这段寄语强调了什么？' },
  { key: 'warn', label: '警示教育', kind: 'article', cat: '警示教育', tag: '警示教育', ask: '这次警示教育的关键教训是什么？' },
]

const topics = ref([])
const allQuestions = ref([])
const rows = ref([])
const loading = ref(false)
const filter = reactive({ kind: '', status: '' })
const dialog = ref(false)
const preview = ref(false)
const saving = ref(false)
const uploading = ref(false)
const fileInput = ref(null)

const form = reactive({
  id: '',
  typeKey: 'case',
  topic: '通用',
  title: '',
  body: '',
  cover: '',
  summary: '',
  question_ids: [],
  status: 'published',
  sort: 0,
  minutes: 0,
  ask: '',
  tag: '',
})

const dialogTitle = computed(() => (form.id ? '编辑内容' : '新建内容'))
const typeDef = computed(() => TYPES.find((t) => t.key === form.typeKey) || TYPES[0])
const paragraphs = computed(() =>
  form.body.split(/\r?\n/).map((s) => s.trim()).filter(Boolean),
)

function typeOf(row) {
  return (
    TYPES.find((t) => t.cat === row.cat && t.kind === row.kind) ||
    TYPES.find((t) => t.kind === row.kind) ||
    TYPES[0]
  )
}

function typeLabel(row) {
  return typeOf(row).label
}

async function load() {
  loading.value = true
  try {
    const data = await api.get('/api/v1/content', { kind: filter.kind, status: filter.status })
    rows.value = data.list || []
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    loading.value = false
  }
}

function reset() {
  Object.assign(form, {
    id: '',
    typeKey: 'case',
    topic: '通用',
    title: '',
    body: '',
    cover: '',
    summary: '',
    question_ids: [],
    status: 'published',
    sort: 0,
    minutes: 0,
    ask: '',
    tag: '',
  })
}

function openCreate() {
  reset()
  dialog.value = true
}

function openEdit(row) {
  const p = row.payload || {}
  reset()
  Object.assign(form, {
    id: row.id,
    typeKey: typeOf(row).key,
    topic: p.topic || '通用',
    title: row.title || '',
    body: Array.isArray(p.body) ? p.body.join('\n') : p.body || '',
    cover: p.cover || '',
    summary: p.summary || '',
    question_ids: [...(row.question_ids || [])],
    status: row.status || 'published',
    sort: row.sort || 0,
    minutes: p.minutes || 0,
    ask: p.ask || '',
    tag: p.tag || '',
  })
  dialog.value = true
}

function pickCover() {
  fileInput.value?.click()
}

async function onCover(e) {
  const file = e.target.files?.[0]
  e.target.value = ''
  if (!file) return
  uploading.value = true
  try {
    const dataUrl = await new Promise((resolve, reject) => {
      const img = new Image()
      const url = URL.createObjectURL(file)
      img.onload = () => {
        const scale = Math.min(1, 1200 / Math.max(img.width, img.height))
        const canvas = document.createElement('canvas')
        canvas.width = Math.round(img.width * scale)
        canvas.height = Math.round(img.height * scale)
        canvas.getContext('2d').drawImage(img, 0, 0, canvas.width, canvas.height)
        URL.revokeObjectURL(url)
        resolve(canvas.toDataURL('image/jpeg', 0.82))
      }
      img.onerror = () => reject(new Error('图片读取失败'))
      img.src = url
    })
    const up = await api.post('/api/upload', { data: dataUrl })
    form.cover = up.url
  } catch (err) {
    ElMessage.error(err.message)
  } finally {
    uploading.value = false
  }
}

function recommendQuestions() {
  const picked = allQuestions.value.filter((q) => q.category === form.topic).slice(0, 5)
  if (!picked.length) {
    ElMessage.warning(`主题「${form.topic}」下还没有题目，可先去题库补题`)
    return
  }
  form.question_ids = picked.map((q) => q.id)
  ElMessage.success(`已按主题选 ${picked.length} 道题`)
}

async function save(status) {
  if (!form.title.trim()) return ElMessage.warning('标题必填')
  if (!paragraphs.value.length) return ElMessage.warning('正文不能为空')
  saving.value = true
  try {
    const t = typeDef.value
    const chars = form.body.replace(/\s/g, '').length
    const payload = {
      id: form.id,
      kind: t.kind,
      cat: t.cat,
      tag: (form.tag || '').trim() || t.tag,
      topic: form.topic || '通用',
      title: form.title.trim(),
      body: form.body,
      cover: form.cover,
      summary: form.summary,
      date: new Date().toISOString().slice(0, 10),
      minutes: form.minutes > 0 ? form.minutes : Math.max(1, Math.ceil(chars / 300)),
      ask: (form.ask || '').trim() || t.ask,
      sort: form.sort || 0,
      status: status || form.status,
      question_ids: form.question_ids,
    }
    const res = await api.post('/api/v1/content', payload)
    if (res?.warning) ElMessage.warning(res.warning)
    else ElMessage.success(status === 'draft' ? '已存草稿' : '已发布')
    dialog.value = false
    await load()
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    saving.value = false
  }
}

async function toggleStatus(row) {
  const next = row.status === 'published' ? 'archived' : 'published'
  const p = row.payload || {}
  try {
    await api.post('/api/v1/content', {
      id: row.id,
      kind: row.kind,
      cat: row.cat,
      tag: p.tag || '',
      topic: p.topic || '通用',
      title: row.title,
      body: Array.isArray(p.body) ? p.body.join('\n') : p.body || '',
      cover: p.cover || '',
      summary: p.summary || '',
      date: p.date || '',
      minutes: p.minutes || 0,
      ask: p.ask || '',
      sort: row.sort || 0,
      status: next,
      question_ids: [...(row.question_ids || [])],
    })
    ElMessage.success(next === 'published' ? '已上架' : '已下架')
    await load()
  } catch (e) {
    ElMessage.error(e.message)
  }
}

async function remove(row) {
  try {
    await ElMessageBox.confirm(`删除「${row.title}」？`, '确认', { type: 'warning' })
  } catch {
    return
  }
  try {
    await api.del(`/api/v1/content/${row.id}`)
    ElMessage.success('已删除')
    await load()
  } catch (e) {
    ElMessage.error(e.message)
  }
}

onMounted(async () => {
  await load()
  try {
    const o = await api.get('/api/options')
    if (o.topics && o.topics.length) topics.value = o.topics
  } catch {}
  try {
    const qs = await api.get('/api/v1/quiz/questions')
    const list = qs.list || qs || []
    allQuestions.value = list.filter((q) => q.status === 'published')
  } catch {
    allQuestions.value = []
  }
})
</script>

<template>
  <div>
    <div class="toolbar">
      <div class="muted">发一篇安全文化/图文：粘正文、选类型和主题、可配图和配题，发布后员工端同时可见。</div>
      <div class="acts">
        <el-select v-model="filter.kind" placeholder="全部类型" clearable style="width: 130px" @change="load">
          <el-option v-for="(label, k) in KIND_FILTER" :key="k" :label="label" :value="k" />
        </el-select>
        <el-select v-model="filter.status" placeholder="全部状态" clearable style="width: 120px" @change="load">
          <el-option v-for="(label, k) in STATUS" :key="k" :label="label" :value="k" />
        </el-select>
        <el-button type="primary" @click="openCreate">新建内容</el-button>
      </div>
    </div>

    <el-table :data="rows" v-loading="loading" size="small">
      <el-table-column label="类型" width="110">
        <template #default="{ row }">
          <el-tag size="small" :type="row.kind === 'culture' ? 'warning' : 'primary'">{{ typeLabel(row) }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="主题" width="110">
        <template #default="{ row }">{{ row.topic || '通用' }}</template>
      </el-table-column>
      <el-table-column label="配题" width="80">
        <template #default="{ row }">{{ (row.question_ids || []).length || '按主题' }}</template>
      </el-table-column>
      <el-table-column prop="title" label="标题" min-width="260" show-overflow-tooltip />
      <el-table-column label="摘要" min-width="200" show-overflow-tooltip>
        <template #default="{ row }">{{ row.payload?.summary || row.payload?.tag || '—' }}</template>
      </el-table-column>
      <el-table-column label="状态" width="90">
        <template #default="{ row }">
          <el-tag size="small" :type="row.status === 'published' ? 'success' : 'info'">
            {{ STATUS[row.status] || row.status }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="更新时间" width="150">
        <template #default="{ row }">{{ fmtTime(row.updated_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="190">
        <template #default="{ row }">
          <el-button link type="primary" @click="openEdit(row)">编辑</el-button>
          <el-button link :type="row.status === 'published' ? 'warning' : 'success'" @click="toggleStatus(row)">
            {{ row.status === 'published' ? '下架' : '上架' }}
          </el-button>
          <el-button link type="danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog v-model="dialog" :title="dialogTitle" width="720px">
      <el-form label-width="92px">
        <el-form-item label="内容类型">
          <el-select v-model="form.typeKey" style="width: 220px">
            <el-option v-for="t in TYPES" :key="t.key" :label="t.label" :value="t.key" />
          </el-select>
          <span class="muted" style="margin-left: 12px">决定员工端展示的分类和角标</span>
        </el-form-item>
        <el-form-item label="主题">
          <el-select v-model="form.topic" filterable style="width: 220px">
            <el-option v-for="t in topics" :key="t" :label="t" :value="t" />
          </el-select>
          <span class="muted" style="margin-left: 12px">和题库分类一致，用于自动匹配相关题</span>
        </el-form-item>
        <el-form-item label="标题"><el-input v-model="form.title" maxlength="80" show-word-limit /></el-form-item>
        <el-form-item label="正文">
          <el-input
            v-model="form.body"
            type="textarea"
            :rows="12"
            placeholder="直接从 Word / 公众号 / 微信群粘贴，空行自动分段"
          />
        </el-form-item>
        <el-form-item label="封面">
          <input ref="fileInput" type="file" accept="image/*" style="display: none" @change="onCover" />
          <div style="display: flex; gap: 12px; align-items: center">
            <img v-if="form.cover" :src="form.cover" alt="封面" style="width: 120px; height: 72px; object-fit: cover; border: 1px solid #ddd" />
            <el-button :loading="uploading" @click="pickCover">{{ form.cover ? '更换封面' : '上传封面' }}</el-button>
            <el-button v-if="form.cover" link type="danger" @click="form.cover = ''">移除</el-button>
            <span class="muted">选填，建议 16:9</span>
          </div>
        </el-form-item>
        <el-form-item label="摘要">
          <el-input v-model="form.summary" maxlength="120" placeholder="选填；不填就取正文第一段" />
        </el-form-item>
        <el-form-item label="高级选项">
          <el-collapse style="width: 100%">
            <el-collapse-item title="排序 / 阅读分钟 / 问 AI 提示 / 角标（不填用默认）" name="adv">
              <div style="display: flex; gap: 16px; flex-wrap: wrap">
                <div>
                  <div class="muted" style="font-size: 12px">排序（小的在前）</div>
                  <el-input-number v-model="form.sort" :min="0" :max="999" />
                </div>
                <div>
                  <div class="muted" style="font-size: 12px">阅读分钟（0=按字数自动）</div>
                  <el-input-number v-model="form.minutes" :min="0" :max="120" />
                </div>
                <div style="flex: 1; min-width: 220px">
                  <div class="muted" style="font-size: 12px">角标（默认跟随类型）</div>
                  <el-input v-model="form.tag" placeholder="如：案例 / 寄语 / 光荣榜" />
                </div>
                <div style="flex: 1; min-width: 260px">
                  <div class="muted" style="font-size: 12px">问 AI 提示（默认按类型生成）</div>
                  <el-input v-model="form.ask" placeholder="详情页「问问 AI」的预置问题" />
                </div>
              </div>
            </el-collapse-item>
          </el-collapse>
        </el-form-item>
        <el-form-item label="配套题目">
          <div style="width: 100%">
            <div style="display: flex; gap: 8px; margin-bottom: 8px">
              <el-button size="small" @click="recommendQuestions">按主题推荐</el-button>
              <span class="muted">选填；不选则员工做题时按主题/岗位自动匹配</span>
            </div>
            <el-select v-model="form.question_ids" multiple filterable style="width: 100%" placeholder="可不选">
              <el-option v-for="q in allQuestions" :key="q.id" :label="`#${q.id} ${q.stem}`" :value="q.id" />
            </el-select>
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialog = false">取消</el-button>
        <el-button @click="preview = true">预览</el-button>
        <el-button :loading="saving" @click="save('draft')">存草稿</el-button>
        <el-button type="primary" :loading="saving" @click="save('published')">发布</el-button>
      </template>
    </el-dialog>

    <el-drawer v-model="preview" title="员工端预览（简版）" size="420px">
      <div style="background: #f2ece0; padding: 16px; min-height: 100%">
        <div style="background: #fffdf6; border: 1px solid #d8cdb6; padding: 16px">
          <span style="display: inline-block; border: 1px solid #a5311f; color: #a5311f; padding: 1px 8px; font-size: 12px">
            {{ typeDef.label }}
          </span>
          <h2 style="font-family: serif; margin: 12px 0 8px">{{ form.title || '（未填标题）' }}</h2>
          <div class="muted" style="font-size: 12px">{{ form.topic }} · {{ new Date().toISOString().slice(0, 10) }}</div>
          <img v-if="form.cover" :src="form.cover" alt="封面" style="width: 100%; margin: 12px 0; border: 1px solid #d8cdb6" />
          <p v-for="(p, i) in paragraphs" :key="i" style="line-height: 1.8; margin: 10px 0">{{ p }}</p>
          <div class="muted" style="font-size: 12px; margin-top: 16px">内容仅供参考，以规程原文和现场指令为准</div>
        </div>
      </div>
    </el-drawer>
  </div>
</template>
