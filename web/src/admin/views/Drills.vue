<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api } from '../../shared/http'

const list = ref([])
const total = ref(0)
const loading = ref(false)
const posts = ref([])
const dialog = ref(false)
const saving = ref(false)
const uploading = ref(false)
const editing = ref(0)

const blank = () => ({
  title: '',
  image_url: '',
  options: ['', '', '', ''],
  answer: 0,
  analysis: '',
  post: '',
  level: 'normal',
  status: 'published',
})
const form = reactive(blank())

async function load() {
  loading.value = true
  try {
    const data = await api.get('/api/v1/drills', { page_size: 100 })
    list.value = data.list || []
    total.value = data.total || 0
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = 0
  Object.assign(form, blank())
  dialog.value = true
}

function openEdit(row) {
  editing.value = row.id
  Object.assign(form, {
    ...blank(),
    ...row,
    options: [...(row.options || [])].concat(['', '', '', '']).slice(0, 4),
  })
  dialog.value = true
}

async function onImage(file) {
  if (!file?.raw) return
  uploading.value = true
  try {
    const dataUrl = await new Promise((resolve, reject) => {
      const r = new FileReader()
      r.onload = () => resolve(r.result)
      r.onerror = () => reject(new Error('图片读取失败'))
      r.readAsDataURL(file.raw)
    })
    const up = await api.post('/api/upload', { data: dataUrl })
    form.image_url = up.url
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    uploading.value = false
  }
}

async function save() {
  const options = form.options.map((o) => String(o || '').trim()).filter(Boolean)
  if (!form.title.trim() || !form.image_url || options.length < 2) {
    ElMessage.warning('题干、图片、至少两个选项必填')
    return
  }
  if (form.answer >= options.length) {
    ElMessage.warning('正确答案超出选项范围')
    return
  }
  saving.value = true
  try {
    const body = {
      title: form.title.trim(),
      image_url: form.image_url,
      options,
      answer: form.answer,
      analysis: form.analysis,
      post: form.post || '',
      level: form.level,
      status: form.status,
    }
    if (editing.value) await api.put(`/api/v1/drills/${editing.value}`, body)
    else await api.post('/api/v1/drills', body)
    ElMessage.success('已保存')
    dialog.value = false
    load()
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    saving.value = false
  }
}

async function remove(row) {
  try {
    await ElMessageBox.confirm(`删除「${row.title}」？`, '确认', { type: 'warning' })
  } catch {
    return
  }
  try {
    await api.del(`/api/v1/drills/${row.id}`)
    ElMessage.success('已删除')
    load()
  } catch (e) {
    ElMessage.error(e.message)
  }
}

onMounted(async () => {
  load()
  try {
    const data = await api.get('/api/v1/posts')
    posts.value = (data.list || data || []).filter((p) => p.status !== 'disabled')
  } catch {
    posts.value = []
  }
})
</script>

<template>
  <div class="page">
    <div class="panel">
      <div class="row-between" style="margin-bottom: 12px">
        <div>
          <h2 class="panel-title">隐患辨识训练</h2>
          <p class="muted">一张现场照片 + 若干判断选项，员工答完看解析；可按岗位投放。</p>
        </div>
        <el-button type="primary" @click="openCreate">新建训练题</el-button>
      </div>

      <el-table :data="list" v-loading="loading" stripe>
        <el-table-column prop="id" label="ID" width="64" />
        <el-table-column label="图片" width="100">
          <template #default="{ row }">
            <img :src="row.image_url" alt="训练图" style="width: 64px; height: 48px; object-fit: cover; border: 1px solid #ddd" />
          </template>
        </el-table-column>
        <el-table-column prop="title" label="题干" min-width="200" />
        <el-table-column label="适用岗位" width="120">
          <template #default="{ row }">{{ row.post || '全员' }}</template>
        </el-table-column>
        <el-table-column label="难度" width="90">
          <template #default="{ row }">{{ { low: '一般', normal: '较重', high: '重大' }[row.level] || row.level }}</template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag :type="row.status === 'published' ? 'success' : 'info'">{{ row.status === 'published' ? '已发布' : '草稿' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="140">
          <template #default="{ row }">
            <el-button link type="primary" @click="openEdit(row)">编辑</el-button>
            <el-button link type="danger" @click="remove(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <el-dialog v-model="dialog" :title="editing ? '编辑训练题' : '新建训练题'" width="640px">
      <el-form label-width="90px">
        <el-form-item label="题干">
          <el-input v-model="form.title" placeholder="如：这处端头支护有什么问题？" />
        </el-form-item>
        <el-form-item label="现场图片">
          <div class="row" style="gap: 12px; align-items: center">
            <img v-if="form.image_url" :src="form.image_url" alt="预览" style="width: 120px; height: 90px; object-fit: cover; border: 1px solid #ddd" />
            <el-upload :auto-upload="false" :show-file-list="false" accept="image/*" :on-change="onImage">
              <el-button :loading="uploading">{{ form.image_url ? '更换图片' : '上传图片' }}</el-button>
            </el-upload>
          </div>
        </el-form-item>
        <el-form-item v-for="(opt, i) in form.options" :key="i" :label="`选项 ${String.fromCharCode(65 + i)}`">
          <el-input v-model="form.options[i]" placeholder="可留空，至少填两个" />
        </el-form-item>
        <el-form-item label="正确答案">
          <el-radio-group v-model="form.answer">
            <el-radio v-for="(opt, i) in form.options" :key="i" :label="i" :disabled="!String(opt || '').trim()">
              {{ String.fromCharCode(65 + i) }}
            </el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="解析">
          <el-input v-model="form.analysis" type="textarea" :rows="3" placeholder="答完给员工看的判定依据" />
        </el-form-item>
        <el-form-item label="适用岗位">
          <el-select v-model="form.post" clearable placeholder="全员" style="width: 100%">
            <el-option label="全员" value="" />
            <el-option v-for="p in posts" :key="p.id" :label="p.name" :value="p.name" />
          </el-select>
        </el-form-item>
        <el-form-item label="难度">
          <el-radio-group v-model="form.level">
            <el-radio label="low">一般</el-radio>
            <el-radio label="normal">较重</el-radio>
            <el-radio label="high">重大</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="状态">
          <el-radio-group v-model="form.status">
            <el-radio label="published">发布</el-radio>
            <el-radio label="draft">草稿</el-radio>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialog = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>
