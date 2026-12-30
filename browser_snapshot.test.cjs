const test = require('node:test')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const {pathToFileURL} = require('node:url')
const {execFileSync} = require('node:child_process')

test('browser_snapshot preserves row context, modal focus, feedback and stable refs', t => {
  const edge = ['ProgramFiles(x86)', 'ProgramFiles', 'LOCALAPPDATA']
    .map(key => path.join(process.env[key] || '', 'Microsoft/Edge/Application/msedge.exe')).find(p => fs.existsSync(p))
  if (!edge) return t.skip('Microsoft Edge unavailable')
  const dir = fs.mkdtempSync(path.join(require('node:os').tmpdir(), 'orvix-snapshot-'))
  t.after(() => fs.rmSync(dir, {recursive:true, force:true, maxRetries:5}))
  const file = path.join(dir,'test.html')
  const script = fs.readFileSync(path.join(__dirname, 'browser_snapshot.js'), 'utf8')
  const targets = fs.readFileSync(path.join(__dirname,'browser_targets.js'),'utf8')
  const probeScript = fs.readFileSync(path.join(__dirname,'browser_probe.js'),'utf8')
  const resolveScript = fs.readFileSync(path.join(__dirname,'browser_shell_windows.go'),'utf8').split('const browserResolveScript = `')[1].split('`')[0]
  fs.writeFileSync(file, `<!doctype html><meta charset="utf-8"><title>服务</title>
    <table><tr><td>甲</td><td>已停止</td><td><button onclick="dlg.showModal()">编辑</button></td></tr></table>
    <a href="/detail">详情</a><input type="password" value="secret">
    <dialog id="dlg"><h2>编辑甲</h2><button onclick="dlg.close()">保存</button></dialog>
    <div role="status"></div><div hidden>隐藏</div>
    <script>
    const dom = (${targets})()
    const snapshot = opts => (${script})(opts,dom)
    const probe = (${probeScript})
    const resolve = opts => (${resolveScript})(opts,dom)
    const read = opts => snapshot(opts || {}).tree
    const check = (ok, msg) => { if (!ok) throw Error(msg) }
    try {
      const first = read()
      check(/甲.*已停止.*编辑/.test(first) && !/隐藏|secret|\\/detail/.test(first), first)
      const ref = Object.keys(__orvixRefs).find(k => __orvixRefs[k].tagName === 'BUTTON')
      const crop = probe({capture:true,ref})
      check(crop.width>0 && crop.width===probe({capture:true,selector:'button'}).width,'crop')
      check(!probe({selector:'button',text:'编辑'}).reason && !probe({selector:'dialog',hidden:true}).reason,'wait')
      check(!resolve({ref}).error,'click target')
      __orvixRefs[ref].click()
      check(probe({selector:'dialog',hidden:true}).reason && probe({audit:true}).tree.includes('未发现明显异常'),'modal focus')
      check(resolve({ref}).error,'blocked click')
      const modal = read({delta:true})
      check(modal.includes('编辑甲') && !modal.includes('已停止') && !__orvixRefs[ref], modal)
      dlg.querySelector('button').click()
      document.querySelector('[role=status]').textContent='保存失败'
      const diff = read({delta:true})
      check(diff.includes('保存失败') && !diff.includes('已停止') && __orvixRefs[ref]?.tagName==='BUTTON', diff)
      check(read({delta:true}).includes('unchanged'), 'unchanged')
      check(read({selector:'[role=status]'}).trim()==='保存失败', 'scope')
      check(probe({feedback:true})==='保存失败','visible feedback')
      const details = read({details:true})
      check(details.includes('/detail') && !details.includes('secret'), 'details')
      for(const selector of ['[','.missing']) {
        let rejected=false
        try { read({selector}) } catch { rejected=true }
        check(rejected, selector)
      }
      document.querySelector('button').remove()
      read()
      check(!__orvixRefs[ref], 'stale ref')
      document.body.innerHTML='<button>重复</button>'.repeat(240)+'<div role="alert">请求失败</div>'
      const large = read()
      check(large.includes('请求失败') && large.includes('truncated'), 'missing feedback after truncation')
      check(read({selector:'button:last-of-type'}).includes('重复'), 'recover beyond limit')
      document.body.innerHTML='<section role="dialog" aria-modal="true"><button>取消</button></section>背景'
      check(!read().includes('背景'), 'aria modal')
      document.querySelector('section').hidden=true
      check(read().includes('背景'), 'restore background')
      document.body.innerHTML='<button id="test" style="width:20px;white-space:nowrap;overflow:hidden">long text</button><div style="position:fixed;inset:0"></div>'
      const audit=probe({audit:true}).tree
      check(audit.includes('中心被遮挡') && audit.includes('可能截断'),audit)
      document.querySelector('div').remove()
      check(!resolve({selector:'#test'}).error && resolve({selector:'#test',focus:true}).error,'unblocked non-input')
      document.body.innerHTML='<p>'+ '说明文字'.repeat(300) + '</p><label>项目<input></label><select aria-label="主题"><option>白</option><option>黑</option></select><table><tr><td>开发</td><td><button>启动</button></td></tr><tr><td>测试</td><td><button>启动</button></td></tr></table><div role="alert">保存失败</div>'
      const full=read({view:'full'}), compact=read({view:'actions'})
      check(compact.length<full.length/2 && compact.includes('保存失败') && compact.includes('开发') && !compact.includes('说明文字'),compact)
      check(read({view:'full',max_chars:256}).length<=256,'budget')
      check(resolve({target:{name:'启动'}}).error.includes('多个'),'ambiguous name')
      check(!resolve({target:{name:'项目',role:'textbox'},focus:true}).error && document.activeElement.tagName==='INPUT','semantic focus')
      check(!resolve({target:{name:'主题'},select:true,option:'黑'}).error && document.querySelector('select').value==='黑','select')
      const firstButton=document.querySelector('button')
      const point=resolve({target:{name:'启动',role:'button',row:'开发'}})
      check(document.elementFromPoint(point.x,point.y)===firstButton,'row match')
      read({view:'actions'})
      const savedRef=Object.keys(__orvixRefs).find(k=>__orvixRefs[k]===firstButton)
      const copy=firstButton.cloneNode(true)
      firstButton.replaceWith(copy)
      check(!resolve({ref:savedRef}).error && __orvixRefs[savedRef]===copy,'stale recovery')
      copy.closest('tr').after(copy.closest('tr').cloneNode(true))
      copy.replaceWith(copy.cloneNode(true))
      check(resolve({ref:savedRef}).error,'ambiguous recovery')
      document.body.innerHTML='<button>保存</button><button>保存</button>'
      read()
      const duplicate=Object.keys(__orvixRefs)[0]
      document.querySelector('button').remove()
      check(resolve({ref:duplicate}).error,'previous duplicate')
      document.body.innerHTML='<button>顶部</button><div style="height:500vh"></div><button>底部</button>'
      scrollTo(0,0)
      const top=read()
      check(top.includes('顶部')&&!top.includes('底部')&&read({view:'full'}).includes('底部'),top)
      scrollTo(0,document.body.scrollHeight)
      check(read().includes('底部'),'scrolled window')
      document.body.textContent='PASS '+full.length+' '+compact.length
    } catch(e) { document.body.textContent=String(e) }
    </script>`)
  const html = execFileSync(edge,['--headless=new','--no-first-run','--disable-background-networking',
    '--user-data-dir='+path.join(dir,'profile'),'--dump-dom',pathToFileURL(file).href],
    {encoding:'utf8',windowsHide:true,timeout:30000,stdio:['ignore','pipe','pipe']})
  assert.match(html, /<body>PASS [0-9]+ [0-9]+<\/body>/)
  t.diagnostic('full/actions characters: '+html.match(/PASS ([0-9]+ [0-9]+)/)[1])
})
