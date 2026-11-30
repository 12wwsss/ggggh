const api = require('../../utils/api.js')

Page({
  data: {
    list: [],
    done: 0,
    correct: 0,
    total: 0,
    loading: true,
    stage: 'list',
    cur: null,
    letters: ['A', 'B', 'C', 'D'],
    choice: -1,
    result: null,
  },

  onLoad() {
    this.load()
  },

  onShow() {
    if (!this.data.loading && this.data.stage === 'list') this.load()
  },

  load() {
    api.drills().then(res => {
      const list = (res.items || []).map(it => ({ ...it, image: api.absUrl(it.image) }))
      this.setData({ list, done: res.done || 0, correct: res.correct || 0, total: res.total || 0, loading: false })
    }).catch(e => {
      this.setData({ loading: false })
      wx.showToast({ title: e.message || '加载失败', icon: 'none' })
    })
  },

  play(e) {
    const id = Number(e.currentTarget.dataset.id)
    const cur = this.data.list.find(x => x.id === id)
    if (!cur) return
    this.setData({ stage: 'play', cur, choice: -1, result: null })
  },

  pick(e) {
    if (this.data.result) return
    this.setData({ choice: Number(e.currentTarget.dataset.i) })
  },

  submit() {
    const { cur, choice } = this.data
    if (choice < 0) return wx.showToast({ title: '先选一个判断', icon: 'none' })
    api.drillAnswer(cur.id, choice).then(res => {
      this.setData({ result: res })
      const list = this.data.list.map(x => (x.id === cur.id ? { ...x, done: res.correct } : x))
      this.setData({ list })
    }).catch(e => wx.showToast({ title: e.message || '提交失败', icon: 'none' }))
  },

  back() {
    this.setData({ stage: 'list', cur: null, result: null })
    this.load()
  },

  goBack() {
    if (this.data.stage === 'play') return this.back()
    wx.navigateBack()
  },
})
