let locks = 0

// 多个浮层叠加时只有最后一个关闭才恢复页面滚动
export function lockScroll() {
  locks++
  document.body.style.overflow = 'hidden'
}

export function unlockScroll() {
  locks = Math.max(0, locks - 1)
  if (locks === 0) document.body.style.overflow = ''
}
