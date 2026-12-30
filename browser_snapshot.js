({selector = '', delta = false, details = false, view = "auto", max_chars = 12500} = {}, dom) => {
  const refs = Object.create(null)
  const state = window.__orvixSnapshotState ||= {ids: new WeakMap(), next: 1, previous: new Map()}
  const {clean,isVisible,labelFor,interactive,modalRoot,identity} = dom
  let root
  if (selector) {
    try { root = document.querySelector(selector) }
    catch { throw Error('CSS 选择器无效: ' + selector) }
    if (!root) throw Error('未匹配到选择器: ' + selector)
  } else {
    root = modalRoot()
  }
  if (!root) throw Error('页面尚未就绪')
  const modal = !selector && root !== document.body
  const actions = view === 'actions'
  const viewport = view === 'viewport' || (view === 'auto' && !selector && !details && !modal &&
    document.documentElement.scrollHeight > innerHeight * 3)
  const inView = el => {
    const r = el.getBoundingClientRect()
    return r.bottom > 0 && r.top < innerHeight && r.right > 0 && r.left < innerWidth
  }
  const bindings = new Map(), seen = new Map()
  const budget = max_chars || 12500
  const lines = []
  let count = 0, size = 0, textSize = 0, truncated = false, focused = ''
  const textLimit = details || selector ? 10000 : 2600
  const feedback = []
  const live = '[role=alert],[role=status],[aria-live=polite],[aria-live=assertive]'
  // Read announcements independently so long lists cannot push the result out of the snapshot.
  if (!selector) {
    for (const el of document.querySelectorAll(live)) {
      if (!isVisible(el)) continue
      const message = clean(el.innerText).slice(0, 300)
      if (message && !feedback.includes(message)) feedback.push(message)
      if (feedback.length === 8) break
    }
  }
  const add = line => {
    if (!line) return
    if (size + line.length + 1 > budget - 86) { truncated = true; return }
    lines.push(line)
    size += line.length + 1
  }
  if (details) add(clean(document.title) + ' ' + location.href.slice(0, 500) + ' ' + innerWidth + 'x' + innerHeight)
  if (modal) add('dialog ' + clean(root.getAttribute('aria-label')))
  for (const message of feedback) add('! ' + message)

  const describe = (el, role) => {
    let ref = state.ids.get(el)
    if (!ref) {
      ref = 'e' + state.next++
      state.ids.set(el, ref)
    }
    const key = identity(el)
    const binding = {key, recover: interactive(el) && !!labelFor(el) && !seen.has(key)}
    if (seen.has(key)) seen.get(key).recover = false
    seen.set(key, binding)
    bindings.set(ref, binding)
    refs[ref] = el
    count++
    const tag = el.tagName
    const kind = role || (tag === 'INPUT' ? el.type : tag === 'A' ? 'link' : tag.toLowerCase())
    const parts = [ref, kind, labelFor(el).slice(0, 120)]
    if (el.matches(':focus')) focused = ref
    if (el.matches(':disabled,[aria-disabled=true]')) parts.push('disabled')
    if (el.checked || el.matches('[aria-checked=true]')) parts.push('checked')
    if (el.matches('[aria-expanded=true]')) parts.push('expanded')
    if (el.matches('[aria-selected=true]')) parts.push('selected')
    if (el.matches('[aria-invalid=true]')) parts.push('invalid')
    if (el.matches('textarea,select,input') && !['password','submit','button','reset','checkbox','radio','file'].includes(el.type)) {
      const value = clean(el.value).slice(0, 80)
      if (value) parts.push('value=' + JSON.stringify(value))
    }
    if (details && tag === 'A' && el.hasAttribute('href')) parts.push(el.getAttribute('href').slice(0, 500))
    return parts.filter(Boolean).join(' ')
  }

  const walk = (el, skipText = false) => {
    if (truncated || count >= 220) { truncated = true; return }
    if (el.matches('script,style,noscript,template,[data-orvix-overlay]')) return
    const style = getComputedStyle(el)
    if (style.display === 'none' || Number(style.opacity) === 0 || style.contentVisibility === 'hidden') return
    const role = clean(el.getAttribute('role')).toLowerCase()
    const control = interactive(el)
    const heading = /^H[1-6]$/.test(el.tagName) || role === 'heading'
    if ((control || heading && !actions) && isVisible(el) && (!viewport || inView(el))) {
      add(describe(el, role))
      skipText = true
    }
    if (el.tagName === 'LABEL' && el.control && root.contains(el.control) &&
        isVisible(el.control) && clean(el.innerText) === labelFor(el.control)) skipText = true
    if (!selector && el.matches(live) && feedback.includes(clean(el.innerText))) skipText = true
    const start = lines.length
    if (el.shadowRoot) for (const child of el.shadowRoot.children) walk(child, skipText)
    for (const child of el.childNodes) {
      if (truncated) break
      if (child.nodeType === 1) walk(child, skipText)
      else if (!skipText && child.nodeType === 3 && style.visibility === 'visible' && (!actions || el.closest('tr,[role=row],[role=alert]')) && (!viewport || inView(el))) {
        const text = clean(child.nodeValue)
        if (!text) continue
        const remaining = Math.min(textLimit - textSize, budget - size - 87)
        if (remaining > 0) add(text.slice(0, remaining))
        if (remaining < text.length && remaining < textLimit - textSize) truncated = true
        textSize += text.length
      }
    }
    // Keep values and action refs together so repeated buttons retain their row context.
    if (el.matches('tr,[role=row]') && lines.length > start) lines.push(lines.splice(start).join(' | '))
  }
  walk(root)
  if (viewport) lines.unshift('viewport, use view=full for all')
  if (focused) lines.unshift('focus ' + focused)
  if (truncated || textSize > textLimit) lines.push('… truncated, use selector')
  if (!lines.length) lines.push('(empty)')
  if (truncated || viewport) for (const saved of bindings.values()) saved.recover = false
  Object.assign(state, {bindings, scope:root, url:location.href, modalRoot:modalRoot()})
  window.__orvixRefs = refs

  // Retain separate page and dialog baselines. Never reuse a baseline across navigation.
  const key = JSON.stringify([location.href, selector, modal, details, view, viewport, budget])
  const last = state.previous.get(key)
  state.previous.delete(key)
  state.previous.set(key, {root: new WeakRef(root), lines})
  if (state.previous.size > 6) state.previous.delete(state.previous.keys().next().value)
  const closed = state.modal && !modal && !selector
  if (!selector) state.modal = modal
  let tree = lines.join('\n')
  if (delta && last?.root.deref() === root) {
    const old = last.lines
    let start = 0, end = 0
    while (start < lines.length && lines[start] === old[start]) start++
    while (end < Math.min(old.length, lines.length) - start &&
      old[old.length - 1 - end] === lines[lines.length - 1 - end]) end++
    const removed = old.length - start - end
    const changed = lines.slice(start, lines.length - end)
    const patch = !removed && !changed.length ? 'unchanged' :
      ['line ' + (start + 1) + ' replace ' + removed, ...changed].join('\n')
    if (patch === 'unchanged' || patch.length < tree.length && patch.length < budget - 16) tree = patch
    if (closed) tree = 'dialog closed\n' + tree
  }
  return {tree}
}
