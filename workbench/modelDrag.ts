import {ref, type ComputedRef} from 'vue'

type Model = {agent:string; id:string}

// 拖动期间切换账号或目录时，丢弃旧位置，避免写入其他账号的默认模型。
export function useModelDrag(
  pickerRows:ComputedRef<Model[]>,
  scope:()=>string,
  clearPickerPreview:()=>void,
  save:(rows:Model[])=>void,
){
  // 保存拖放顺序并更新新会话默认值，保持当前对话不变。
  function moveModel(from: number, slot: number) {
    const rows = [...pickerRows.value]
    if (!rows[from] || slot < 0 || slot > rows.length || slot === from || slot === from + 1) return
    const [item] = rows.splice(from, 1)
    rows.splice(slot > from ? slot - 1 : slot, 0, item)
    save(rows)
  }
  const modelDrag = ref<{from:number; slot:number; rows:Model[]; scope:string}>()
  // 原生拖动保留单击和双击，数据只在当前弹层内使用。
  function startModelDrag(event: DragEvent, from: number) {
    if (!event.dataTransfer) return
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('application/x-orvix-model', String(from))
    clearPickerPreview()
    modelDrag.value = {from, slot:-1, rows:pickerRows.value, scope:scope()}
  }
  // 依据模型行中点显示插入线，指针靠近列表边缘时滚动。
  function hoverModelDrag(event: DragEvent) {
    const drag = modelDrag.value
    if (!drag) return
    event.preventDefault()
    const list = event.currentTarget as HTMLElement
    const rect = list.getBoundingClientRect()
    const y = event.clientY
    if (y < rect.top + 24) list.scrollTop -= 12
    else if (y > rect.bottom - 24) list.scrollTop += 12
    const index = Array.from(list.children).findIndex(el => {
      const box = el.getBoundingClientRect()
      return y < box.top + box.height / 2
    })
    drag.slot = index < 0 ? drag.rows.length : index
  }
  // 目录在拖动途中刷新时取消本次排序，避免移动错误的模型。
  function finishModelDrag() {
    const drag = modelDrag.value
    modelDrag.value = undefined
    if (drag && drag.scope===scope() && drag.rows.every((row,i) => row.id === pickerRows.value[i]?.id && row.agent === pickerRows.value[i]?.agent)
        && drag.rows.length === pickerRows.value.length) moveModel(drag.from, drag.slot)
  }
  return {modelDrag,startModelDrag,hoverModelDrag,finishModelDrag,moveModel}
}
