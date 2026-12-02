import { onBeforeUnmount, onMounted } from 'vue'

// 管理端定时刷新：默认 60 秒拉一次；标签页不可见时跳过，切回来立刻补一次。
// load 建议实现为 load(silent)，轮询时不要整页 loading，避免每次都闪遮罩。
export function useAutoRefresh(load, interval = 60000) {
  let timer = null
  const tick = () => {
    if (document.visibilityState === 'visible') load()
  }
  const onVisible = () => {
    if (document.visibilityState === 'visible') load()
  }
  onMounted(() => {
    timer = setInterval(tick, interval)
    document.addEventListener('visibilitychange', onVisible)
  })
  onBeforeUnmount(() => {
    if (timer) clearInterval(timer)
    timer = null
    document.removeEventListener('visibilitychange', onVisible)
  })
}
