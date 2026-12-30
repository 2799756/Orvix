opts => {
  const visible = el => !!el && el.checkVisibility({checkOpacity:true,checkVisibilityCSS:true}) &&
    el.getClientRects().length && el.getBoundingClientRect().width > 0 && el.getBoundingClientRect().height > 0
  const clean = text => (text || '').replace(/\s+/g,' ').trim()
  const select = () => document.querySelector(opts.selector)
  if (opts.capture) {
    const el = opts.ref ? window.__orvixRefs?.[opts.ref] : select()
    if (!el?.isConnected || !visible(el)) throw Error('截图目标不存在或不可见')
    const r = el.getBoundingClientRect()
    return {x:r.left+scrollX, y:r.top+scrollY,width:r.width,height:r.height}
  }
  if (opts.feedback) {
    const messages = []
    for (const el of document.querySelectorAll('[role=status],[role=alert],[aria-live=polite],[aria-live=assertive]')) {
      if (!visible(el)) continue
      const text = clean(el.innerText).slice(0,160)
      if (text && !messages.includes(text)) messages.push(text)
      if (messages.length === 3) break
    }
    return messages.join(' | ')
  }
  if (opts.audit) {
    const root = opts.selector ? select() : Array.from(document.querySelectorAll('dialog:modal,[aria-modal=true]')).filter(visible).at(-1) || document.body
    if (!root || !visible(root)) throw Error('未找到可见检查区域')
    const issues = []
    if (!opts.selector && document.documentElement.scrollWidth > innerWidth + 1) issues.push('页面横向溢出')
    const focus = document.activeElement
    if (root.matches('dialog:modal,[aria-modal=true]') && !root.contains(focus)) issues.push('焦点在弹窗外')
    const controls = 'button,input,select,textarea,a[href],[role=button],[tabindex],label,h1,h2,h3,td,th,dialog,[role=dialog]'
    let checked = 0
    for (const el of [root,...root.querySelectorAll(controls)]) {
      if (!visible(el) || el.closest('[data-orvix-overlay]')) continue
      const r = el.getBoundingClientRect()
      if ((r.bottom <= 0 || r.top >= innerHeight) && !el.matches('dialog,[role=dialog]')) continue
      const name = el.localName + (el.id ? '#'+el.id : ' '+clean(el.getAttribute('aria-label') || el.innerText).slice(0,32))
      const style = getComputedStyle(el)
      checked++
      if (r.left < -1 || r.right > innerWidth+1 || (el.matches('dialog,[role=dialog]') && (r.top < 0 || r.bottom > innerHeight))) issues.push('越界 '+name)
      if (!el.matches('input,textarea,select') && ((el.scrollWidth > el.clientWidth+2 && /hidden|clip/.test(style.overflowX)) ||
          (el.scrollHeight > el.clientHeight+2 && /hidden|clip/.test(style.overflowY)))) issues.push('可能截断 '+name)
      if (el.matches('button,input,select,textarea,a[href],[role=button]') && !el.matches(':disabled,[aria-disabled=true]')) {
        const x = r.left+r.width/2, y = r.top+r.height/2
        const hit = document.elementFromPoint(x,y)
        if ((!hit && x>=0 && x<innerWidth && y>=0 && y<innerHeight) || hit && !el.contains(hit) && hit.closest('label')?.control !== el) issues.push('中心被遮挡 '+name+' ← '+(hit?.localName || '未知'))
      }
      if (issues.length >= 20) { issues.push('…'); break }
    }
    return {tree:'检查 '+checked+' 个可见元素\n'+(issues.join('\n') || '未发现明显异常')}
  }
  if (opts.selector && Array.from(document.querySelectorAll(opts.selector)).some(visible) === !!opts.hidden)
    return {reason:opts.hidden?'元素仍可见':'元素尚不可见'}
  if (opts.text && !document.body?.innerText.includes(opts.text)) return {reason:'尚未出现指定文本'}
  if (opts.url_contains && !location.href.includes(opts.url_contains)) return {reason:'网址尚未匹配'}
  if (!opts.stable) return {}
  if (document.readyState === 'loading' || document.fonts?.status === 'loading') return {reason:'页面或字体仍在加载'}
  const positions = [document.documentElement.scrollWidth,document.documentElement.scrollHeight,scrollX,scrollY]
  for (const el of document.querySelectorAll('body,main,dialog,button,input,img,h1,h2,[role=button]')) {
    const r = el.getBoundingClientRect()
    if (r.bottom > 0 && r.top < innerHeight && !el.closest('[data-orvix-overlay]'))
      positions.push(Math.round(r.x),Math.round(r.y),Math.round(r.width),Math.round(r.height))
    if (positions.length >= 256) break
  }
  return {layout:positions.join(',')}
}
