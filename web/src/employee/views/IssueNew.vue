<script setup>
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { showToast } from 'vant'
import { api } from '../../shared/http'

const router = useRouter()
const title = ref('')
const description = ref('')
const location = ref('')
const severity = ref('normal')
const cateId = ref(null)
const cates = ref([])
const recentLocs = ref([])
const files = ref([]) // { file, preview }
const busy = ref(false)
const fileInput = ref(null)

onMounted(async () => {
  try {
    cates.value = await api.get('/api/v1/issue-cates')
  } catch {
    cates.value = []
  }
  try {
    const data = await api.get('/api/v1/issues', { page_size: 10 })
    const seen = new Set()
    recentLocs.value = (data.list || [])
      .map((i) => (i.location || '').trim())
      .filter((v) => v && !seen.has(v) && seen.add(v))
      .slice(0, 5)
  } catch {
    recentLocs.value = []
  }
})

function pickPhotos() {
  fileInput.value?.click()
}

// 压缩到长边 1280、JPEG 0.8，单张控制在 1MB 内，井下弱网也传得动
function compress(file) {
  return new Promise((resolve) => {
    const img = new Image()
    const url = URL.createObjectURL(file)
    img.onload = () => {
      const scale = Math.min(1, 1280 / Math.max(img.width, img.height))
      const canvas = document.createElement('canvas')
      canvas.width = Math.round(img.width * scale)
      canvas.height = Math.round(img.height * scale)
      canvas.getContext('2d').drawImage(img, 0, 0, canvas.width, canvas.height)
      URL.revokeObjectURL(url)
      canvas.toBlob((blob) => resolve(blob), 'image/jpeg', 0.8)
    }
    img.onerror = () => resolve(null)
    img.src = url
  })
}

async function onFiles(e) {
  const picked = Array.from(e.target.files || [])
  e.target.value = ''
  for (const f of picked) {
    if (files.value.length >= 3) {
      showToast('最多 3 张照片')
      break
    }
    if (!/^image\//.test(f.type)) continue
    const blob = await compress(f)
    if (!blob) continue
    files.value.push({ file: new File([blob], 'photo.jpg', { type: 'image/jpeg' }), preview: URL.createObjectURL(blob) })
  }
}

function removePhoto(i) {
  URL.revokeObjectURL(files.value[i].preview)
  files.value.splice(i, 1)
}

async function submit() {
  if (!title.value.trim()) {
    showToast('请填写问题标题')
    return
  }
  busy.value = true
  try {
    const issue = await api.post('/api/v1/issues', {
      title: title.value.trim(),
      description: description.value.trim(),
      location: location.value.trim(),
      severity: severity.value,
      cate_id: cateId.value || null,
    })
    // 先建单再传照片：附件接口挂在问题 id 下
    let failed = 0
    for (const item of files.value) {
      try {
        await api.upload(`/api/v1/issues/${issue.id}/attachments`, item.file)
      } catch {
        failed++
      }
    }
    if (failed) showToast(`已上报，${failed} 张照片没传上，可在详情页补传`)
    else showToast('已上报')
    router.replace(`/issues/${issue.id}`)
  } catch (e) {
    showToast(e.message)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="app-shell">
    <van-nav-bar title="上报问题" left-arrow @click-left="$router.back()" />
    <div class="page pad">
      <van-cell-group inset>
        <van-field v-model="title" label="标题" placeholder="一句话说明问题，如：1302 端头支护不足" maxlength="60" />
        <van-field v-model="location" label="地点" placeholder="如：1302 工作面端头 3# 架" maxlength="60" />
        <van-field
          v-model="description"
          label="描述"
          type="textarea"
          rows="3"
          autosize
          placeholder="现象、风险，便于区队受理整改"
          maxlength="500"
        />
        <van-field label="分类">
          <template #input>
            <van-radio-group v-model="cateId" direction="horizontal" style="flex-wrap: wrap">
              <van-radio v-for="c in cates" :key="c.id" :name="c.id">{{ c.name }}</van-radio>
            </van-radio-group>
          </template>
        </van-field>
        <van-field label="严重程度">
          <template #input>
            <van-radio-group v-model="severity" direction="horizontal">
              <van-radio name="low">一般</van-radio>
              <van-radio name="normal">较重</van-radio>
              <van-radio name="high">重大</van-radio>
            </van-radio-group>
          </template>
        </van-field>
      </van-cell-group>

      <div v-if="recentLocs.length" class="loc-chips">
        <span class="muted" style="font-size: 13px">常用地点：</span>
        <button v-for="l in recentLocs" :key="l" class="loc-chip" @click="location = l">{{ l }}</button>
      </div>

      <div class="muted" style="margin: 16px 0 8px">现场照片（选填，最多 3 张）</div>
      <input ref="fileInput" type="file" accept="image/*" capture="environment" multiple style="display: none" @change="onFiles" />
      <div class="shots">
        <div v-for="(f, i) in files" :key="i" class="shot">
          <img :src="f.preview" alt="现场照片" />
          <button class="shot-del" @click="removePhoto(i)">×</button>
        </div>
        <button v-if="files.length < 3" class="shot-add" @click="pickPhotos">＋ 拍照</button>
      </div>

      <div style="margin: 16px 0">
        <van-button block type="primary" :loading="busy" @click="submit">提交上报</van-button>
      </div>
      <p class="muted" style="padding: 0 8px">上报后可跟踪受理、整改、验收与闭环全过程。</p>
    </div>
  </div>
</template>

<style scoped>
.loc-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  margin-top: 12px;
}
.loc-chip {
  border: 1px solid var(--rule-strong);
  background: var(--paper-2);
  color: var(--ink-2);
  padding: 6px 10px;
  font-size: 13px;
  cursor: pointer;
}
.shots {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
}
.shot {
  position: relative;
  width: 92px;
  height: 92px;
  border: 1px solid var(--rule);
}
.shot img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.shot-del {
  position: absolute;
  right: -6px;
  top: -6px;
  width: 22px;
  height: 22px;
  border-radius: 11px;
  border: none;
  background: var(--ink);
  color: var(--paper-2);
  cursor: pointer;
}
.shot-add {
  width: 92px;
  height: 92px;
  border: 1px dashed var(--rule-strong);
  background: var(--paper-2);
  color: var(--ink-3);
  font-size: 13px;
  cursor: pointer;
}
</style>
