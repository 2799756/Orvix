// 在浏览器预览页执行。按实际渲染的控件扫描，新增按钮不需要单独登记。
module.exports=function inspectUI(){
  let previous=new Set()
  let step=0
  return function scan(){
    step++
    const issues=new Set()
    const scope=document.querySelector('dialog[open], [aria-modal=true]')||document
    for(const el of scope.querySelectorAll('button:not(:disabled),input:not(:disabled),textarea:not(:disabled),select:not(:disabled),[role=button],a[href]')){
      if(el.matches('select > button')||el.closest('[inert],[aria-disabled=true]')||!el.checkVisibility({opacityProperty:true,visibilityProperty:true}))continue
      const style=getComputedStyle(el)
      if(style.pointerEvents==='none'||style.opacity<0.3)continue
      const r=el.getBoundingClientRect()
      if(r.width<5||r.height<5)continue
      let left=Math.max(r.left,0),right=Math.min(r.right,innerWidth),top=Math.max(r.top,0),bottom=Math.min(r.bottom,innerHeight)
      let scroll=false
      // 顶层弹出菜单不受原 DOM 祖先的 overflow 裁剪。
      for(let p=el.parentElement;p;p=p.matches(':popover-open,:modal')?null:p.parentElement){
        const s=getComputedStyle(p)
        if(s.opacity<0.3){scroll=true;break}
        if(s.overflowX==='visible'&&s.overflowY==='visible')continue
        const b=p.getBoundingClientRect()
        if(s.overflowX!=='visible'){left=Math.max(left,b.left);right=Math.min(right,b.right)}
        if(s.overflowY!=='visible'){top=Math.max(top,b.top);bottom=Math.min(bottom,b.bottom)}
        if(/auto|scroll/.test(s.overflowY)&&p.scrollHeight>p.clientHeight+1&&(r.bottom>b.bottom+1||r.top<b.top-1))scroll=true
        if(/auto|scroll/.test(s.overflowX)&&p.scrollWidth>p.clientWidth+1&&(r.right>b.right+1||r.left<b.left-1))scroll=true
      }
      if(scroll||right<=left||bottom<=top)continue
      const label=(el.getAttribute('aria-label')||el.title||el.textContent.trim()||el.className||el.tagName).slice(0,30)
      const hits=[0.25,0.5,0.75].map(f=>document.elementFromPoint(left+(right-left)*f,(top+bottom)/2))
      if(hits.some(hit=>el.contains(hit)||hit?.closest('label')?.control===el)){
        if(right-left<r.width*0.5||bottom-top<r.height*0.5)issues.add(label+'大半被裁剪')
      }else if(hits.every(hit=>{
        const layer=hit?.closest('[role=menu],[role=dialog],dialog,[popover]')
        return hit&&(!layer||layer.contains(el))
      })){
        issues.add(label+'被遮挡 '+(hits[1].closest('[class]')?.getAttribute('class')||hits[1].tagName).slice(0,32))
      }
    }
    const stable=[...issues].filter(issue=>previous.has(issue))
    previous=issues
    if(stable.length)throw Error('界面巡检 '+location.hash+' '+innerWidth+'px 第'+step+'步 '+stable.slice(0,3).join(' / '))
  }
}

