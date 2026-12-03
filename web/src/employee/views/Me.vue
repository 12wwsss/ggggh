<script setup>
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { showDialog, showToast } from 'vant'
import { api, clearSession, getUser } from '../../shared/http'
import { roleText } from '../../shared/format'
import { useLarge } from '../../shared/large'

const router = useRouter()
const user = ref(getUser() || {})
const oldPassword = ref('')
const newPassword = ref('')
const busy = ref(false)
const large = useLarge()
const summary = ref(null)
const contact = ref('')

onMounted(async () => {
  const [sum, opts] = await Promise.all([
    api.get('/api/employee/summary').catch(() => null),
    api.get('/api/options').catch(() => null),
  ])
  summary.value = sum
  contact.value = (opts && opts.contact) || ''
})

function callSafety() {
  if (contact.value) window.location.href = 'tel:' + contact.value
}
const isLeader = ['admin', 'dept_leader', 'safety'].includes((getUser() || {}).role)

async function changePassword() {
  if (!oldPassword.value || !newPassword.value) {
    showToast('请填写原口令与新口令')
    return
  }
  if (newPassword.value.length < 8) {
    showToast('新口令至少 8 位')
    return
  }
  busy.value = true
  try {
    await api.post('/api/v1/auth/password', {
      old_password: oldPassword.value,
      new_password: newPassword.value,
    })
    oldPassword.value = ''
    newPassword.value = ''
    showToast('口令已更新')
  } catch (e) {
    showToast(e.message)
  } finally {
    busy.value = false
  }
}

async function logout() {
  try {
    await showDialog({ title: '退出登录', message: '确定要退出当前账号吗？' })
  } catch {
    return
  }
  clearSession()
  router.replace('/login')
}
</script>

<template>
  <div class="page">
    <van-nav-bar title="我的" />
    <div class="pad">
      <div class="card">
        <div class="row">
          <div
            class="icon"
            style="width: 48px; height: 48px; border-radius: 50%; background: var(--seal-tint); color: var(--seal); font-family: var(--font-serif)"
          >
            {{ (user.name || '员')[0] }}
          </div>
          <div>
            <strong style="font-size: 16px">{{ user.name }}</strong>
            <div class="muted">{{ user.dept_name }} · {{ user.post || roleText[user.role] }}</div>
          </div>
        </div>
      </div>

      <div v-if="summary" class="card" style="margin-bottom: 12px">
        <div class="row-between">
          <strong>我的学习</strong>
          <van-tag v-if="summary.qualified" type="success">学时已达标</van-tag>
        </div>
        <div class="stat-row">
          <div><b>{{ summary.hours || 0 }}</b><span>/{{ summary.targetHours || 72 }} 学时</span></div>
          <div><b>{{ summary.readCount || 0 }}</b><span>已学内容</span></div>
          <div><b>{{ summary.quiz?.attempts || 0 }}</b><span>答题次数</span></div>
          <div><b>{{ summary.issue?.pending || 0 }}</b><span>待办问题</span></div>
        </div>
        <div class="bar"><span :style="{ width: Math.min(100, Math.round(((summary.hours || 0) / (summary.targetHours || 72)) * 100)) + '%' }"></span></div>
      </div>

      <van-cell-group inset style="margin-bottom: 12px">
        <van-cell title="账号" :value="user.username" />
        <van-cell title="角色" :value="roleText[user.role] || user.role" />
        <van-cell title="智能问答" is-link @click="router.push('/ask')" />
        <van-cell title="待办" is-link @click="router.push('/todos')" />
        <van-cell title="消息中心" is-link @click="router.push('/messages')" />
        <van-cell title="新员工带培" is-link @click="router.push('/training')" />
        <van-cell title="在线考试" is-link @click="router.push('/exams')" />
        <van-cell title="学习档案" is-link @click="router.push('/learn')" />
        <van-cell title="练题" is-link @click="router.push('/practice')" />
        <van-cell title="题库浏览" is-link @click="router.push('/bank')" />
        <van-cell title="隐患辨识训练" is-link @click="router.push('/drill')" />
        <van-cell title="错题本" is-link @click="router.push('/wrong')" />
        <van-cell title="岗位风险" is-link @click="router.push('/risks')" />
        <van-cell v-if="contact" title="安全科电话" :value="contact" is-link @click="callSafety" />
        <van-cell title="帮助与设置" is-link @click="router.push('/settings')" />
        <van-cell v-if="isLeader" title="问题处理" is-link @click="router.push('/issues')" />
        <van-cell v-else title="我的问题" is-link @click="router.push('/issues')" />
        <van-cell title="大字模式" label="字更大、按钮更大">
          <template #right-icon>
            <van-switch :model-value="large" size="26" @update:model-value="(v) => (large = v)" />
          </template>
        </van-cell>
      </van-cell-group>

      <div class="card">
        <strong>修改口令</strong>
        <van-field v-model="oldPassword" type="password" label="原口令" placeholder="请输入原口令" style="margin-top: 8px" />
        <van-field v-model="newPassword" type="password" label="新口令" placeholder="至少 8 位" />
        <div style="margin-top: 12px">
          <van-button block size="small" type="primary" :loading="busy" @click="changePassword">保存</van-button>
        </div>
      </div>

      <div style="margin: 16px 0">
        <van-button block plain type="danger" @click="logout">退出登录</van-button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.stat-row {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  margin-top: 12px;
}
.stat-row > div {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.stat-row b {
  font-size: 22px;
  font-family: var(--font-serif);
  color: var(--ink);
  line-height: 1.2;
}
.stat-row span {
  font-size: 12px;
  color: var(--ink-3);
}
.bar {
  height: 6px;
  background: var(--rule);
  margin-top: 10px;
}
.bar span {
  display: block;
  height: 100%;
  background: var(--seal);
}
</style>
