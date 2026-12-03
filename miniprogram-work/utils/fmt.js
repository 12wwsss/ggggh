// 选项文本清洗：题库里部分选项自带 "A."/"B、" 前缀，渲染前去掉，避免「A. A. xxx」。
const OPTION_LABEL = /^\s*[A-Ha-h][.、)．:：]\s*/

function optionText(text) {
  return String(text || '').replace(OPTION_LABEL, '')
}

module.exports = { optionText }
