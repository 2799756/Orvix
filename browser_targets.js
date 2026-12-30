() => {
  const interactiveTags = new Set(['A','BUTTON','INPUT','TEXTAREA','SELECT','SUMMARY','OPTION']);
  const interactiveRoles = new Set(['button','link','textbox','searchbox','checkbox','radio','switch','tab','menuitem','option','combobox','listbox','slider','spinbutton']);

  const clean = s => String(s || '').replace(/\s+/g, ' ').trim();
  const isVisible = el => {
    if (!el || el.nodeType !== 1) return false;
    if (el.hasAttribute('data-orvix-overlay') || el.closest('[data-orvix-overlay]')) return false;
    const cs = getComputedStyle(el);
    if (cs.display === 'none' || cs.visibility === 'hidden' || Number(cs.opacity) === 0) return false;
    const r = el.getBoundingClientRect();
    return r.width > 1 && r.height > 1;
  };
  const labelFor = el => {
    const aria = clean(el.getAttribute('aria-label'));
    if (aria) return aria;
    const by = el.getAttribute('aria-labelledby');
    if (by) {
      const txt = by.split(/\s+/).map(id => clean(document.getElementById(id)?.innerText)).filter(Boolean).join(' ');
      if (txt) return txt;
    }
    if (el.id) {
      const lb = document.querySelector('label[for="' + CSS.escape(el.id) + '"]');
      if (lb) {
        const txt = clean(lb.innerText);
        if (txt) return txt;
      }
    }
    const parentLabel = el.closest('label');
    if (parentLabel && el.matches('input,textarea,select')) {
      const txt = clean(parentLabel.innerText);
      if (txt) return txt;
    }
    return clean(el.getAttribute('placeholder') || el.getAttribute('title') || el.getAttribute('alt') || (el.tagName === 'INPUT' && ['submit','button','reset'].includes(el.type) ? el.value : el.matches('textarea,select,[contenteditable]') ? '' : el.innerText));
  };
  const modalSelector = 'dialog:modal,[aria-modal="true"]:is(dialog,[role=dialog],[role=alertdialog])'
  const modalRoot = () => {
    const dialogs = Array.from(document.querySelectorAll(modalSelector)).filter(isVisible)
    const focused = document.activeElement?.closest(modalSelector)
    return dialogs.includes(focused) ? focused : dialogs.at(-1) || document.body
  }
  const interactive = el => interactiveTags.has(el.tagName) ||
    interactiveRoles.has(clean(el.getAttribute('role')).toLowerCase()) ||
    (el.isContentEditable && !el.parentElement?.isContentEditable) || el.tabIndex >= 0
  const role = el => el.getAttribute('role')?.toLowerCase() ||
    (el.matches('button,input:is([type=button],[type=submit],[type=reset])') ? 'button' :
     el.matches('input:is([type=checkbox],[type=radio])') ? el.type :
     el.matches('input,textarea,[contenteditable=true]') ? 'textbox' :
     el.matches('select') ? 'combobox' : el.matches('a') ? 'link' : el.localName)
  const rowOf = el => el.closest('tr,[role=row]')
  const rowName = el => clean(rowOf(el)?.innerText)
  const identity = el => {
    const scope = el.closest('form,dialog,[role=dialog],[role=alertdialog]')
    const row = rowOf(el)
    return JSON.stringify([el.localName, el.type, role(el), labelFor(el), el.id,
      el.getAttribute('name'), el.getAttribute('data-testid'), el.getAttribute('href'),
      scope?.id, scope?.getAttribute('aria-label'), row?.id, row?.getAttribute('data-key'), rowName(el)])
  }
  function* controls(root) {
    if (!root || root.matches('script,style,template,[data-orvix-overlay]')) return
    if (interactive(root) && isVisible(root) && root.checkVisibility({checkOpacity:true,checkVisibilityCSS:true})) yield root
    if (root.shadowRoot) for (const child of root.shadowRoot.children) yield* controls(child)
    for (const child of root.children) yield* controls(child)
  }
  const locate = opts => {
    const state = window.__orvixSnapshotState
    const saved = opts.ref && state?.bindings?.get(opts.ref)
    const root = modalRoot()
    if (opts.ref) {
      const old = window.__orvixRefs?.[opts.ref]
      if (!old || !saved || state.url !== location.href || state.modalRoot !== root)
        return {error:'元素引用失效，请重新获取快照'}
      if (old.isConnected && identity(old) === saved.key) return {el:old}
      if (!saved.recover || old.isConnected || !state.scope?.isConnected)
        return {error:'目标已改变，请重新获取快照'}
    }
    const target = opts.target
    const candidates = []
    for (const el of controls(saved ? state.scope : root)) {
      if (saved) {
        if (identity(el) !== saved.key) continue
      } else {
        if (!target?.name || clean(target.name) !== labelFor(el)) continue
        if (target.role && clean(target.role).toLowerCase() !== role(el)) continue
        if (target.row && !rowName(el).includes(clean(target.row))) continue
      }
      candidates.push(el)
      if (candidates.length === 4) break
    }
    if (!candidates.length) return {error:'找不到匹配控件，请检查名称、角色或所在行'}
    if (candidates.length > 1) return {error:'匹配多个控件，请指定角色、所在行或编号：' +
      candidates.map(el => [role(el), labelFor(el), rowName(el)].join(' ').slice(0,90)).join(' | ')}
    const el = candidates[0]
    if (saved) {
      state.ids.set(el, opts.ref)
      window.__orvixRefs[opts.ref] = el
    }
    return {el}
  }
  return {clean,isVisible,labelFor,interactive,modalRoot,identity,locate}
}
