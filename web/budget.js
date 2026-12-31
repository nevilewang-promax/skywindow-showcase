'use strict'
const $ = id => document.getElementById(id)
const dialog = document.querySelector('dialog')
const statusText = {ok:'Normal', paced:'Slowed', cooldown:'Cooldown', exhausted:'Exhausted', paused:'Paused'}
const purposes = {'adsb.fi':'Positions and probes', adsbdb:'Routes and probes', 'adsb.lol':'Probes only', 'airplanes.live':'Probes only', 'open-meteo':'Airport weather'}
const number = n => n.toLocaleString('en-GB')
const errors = {
  invalid_request:'Reload and try again.',
  invalid_budget:'Check the source and daily limit.',
  forbidden:'Open the budget page from the control panel.',
  unsupported_media_type:'Unsupported format. Reload and retry.',
  budget_unavailable:'Budget storage unavailable. Try again.',
  missing:'Budget API unavailable.'
}
let report, received, pending = false
const cards = new Map()
const fields = new Map()

function draw(data) {
  const format = new Intl.DateTimeFormat('en-GB',{
    timeZone:data.timezone, hourCycle:'h23',hour:'2-digit',minute:'2-digit',second:'2-digit'
  })
  const clock = value => format.format(new Date(value))
  const day = new Intl.DateTimeFormat('sv-SE',{timeZone:data.timezone})
  function stamp(value) {
    const date = day.format(new Date(value))
    return (date === data.date ? '' : date.slice(5)+' ') + clock(value)
  }
  $('updated').textContent = clock(data.generatedAt)+' updated'
  $('reset').textContent = (data.timezone === 'Europe/Helsinki' ? 'Helsinki time' : data.timezone) +
    '\n'+stamp(data.resetsAt)+' reset'
  for (const [id,card] of cards) {
    if (!data.sources.some(s => s.id === id)) {
      card.remove()
      cards.delete(id)
    }
  }
  for (const s of data.sources) {
    if (!cards.has(s.id)) {
      const row = $('source').content.firstElementChild.cloneNode(true)
      cards.set(s.id,row)
      $('sources').append(row)
    }
    const card = cards.get(s.id)
    card.dataset.status = s.status
    const put = (name,value) => { card.querySelector('.'+name).textContent = value }
    put('name',s.id)
    put('purpose',purposes[s.id] || '')
    put('badge',statusText[s.status] || s.status)
    put('amount','Used '+number(s.used)+' / '+number(s.dailyLimit))
    put('remaining','Remaining '+number(s.remaining)+' requests')
    const bar = card.querySelector('progress')
    bar.max = s.dailyLimit || 1
    bar.value = s.dailyLimit ? Math.min(s.used,s.dailyLimit) : 0
    bar.setAttribute('aria-label',s.id+' Usage today')
    const pct = 100*s.used/s.dailyLimit
    put('percent',!s.dailyLimit ? 'Paused' : pct > 0 && pct < 0.1 ? '<0.1%' : number(Math.floor(pct*10)/10)+'%')
    put('estimate',s.estimatedExhaustionAt ? 'Expected to run out at '+stamp(s.estimatedExhaustionAt)+' local time' : 'No exhaustion forecast')
    put('recent',number(s.recentRequests)+' requests')
    put('last',s.lastRequestAt ? stamp(s.lastRequestAt) : 'No requests')
    put('gap',number(s.minIntervalSec)+' s')
    put('retry',s.retryAt ? stamp(s.retryAt) : s.status === 'paused' ? 'Resume manually' : 'Ready')
  }
  report = data
  received = Date.now()
  countdown()
}

function countdown() {
  if (!report || document.hidden) return
  const now = Date.parse(report.generatedAt) + (Date.now() - received)
  for (const s of report.sources) {
    const wait = cards.get(s.id).querySelector('.wait')
    if (!s.retryAt) {
      wait.textContent = ''
      continue
    }
    const seconds = Math.ceil((Date.parse(s.retryAt)-now)/1000)
    const duration = [Math.floor(seconds/3600), Math.floor(seconds/60)%60, seconds%60]
      .map(value => String(value).padStart(2,'0')).join(':')
    wait.textContent = seconds > 0 ? 'Retry in '+duration :
      s.status === 'ok' ? '' : 'Waiting for status update'
  }
}

function invalid(field,message) {
  field.error.textContent = message
  field.input.setAttribute('aria-invalid','true')
  field.input.focus()
}
function changes() {
  return Object.fromEntries([...fields].filter(([,f]) => f.input.valueAsNumber !== f.limit)
    .map(([id,f]) => [id,f.input.valueAsNumber]))
}
function previewChanges() {
  const draft = Object.entries(changes())
  $('changes').replaceChildren()
  for (const [id,value] of draft) {
    const line = document.createElement('div')
    const field = fields.get(id)
    const to = !field.input.validity.valid ? 'Enter an integer from 0 to 1,000,000' :
      !value ? 'Pause' : number(value)+(value <= field.used ? ' (exhausted)':'')
    line.textContent = id+' '+number(field.limit)+' → '+to
    $('changes').append(line)
  }
  $('save').disabled = pending || !draft.length
}
$('edit').onclick = () => {
  $('problem').textContent = ''
  $('inputs').replaceChildren()
  fields.clear()
  for (const s of report.sources) {
    const label = document.createElement('label')
    label.className = 'row'
    label.innerHTML = '<span></span><input type="number" inputmode="numeric" min="0" max="1000000" step="1" required><small role="alert"></small>'
    label.firstChild.textContent = s.id
    const input = label.querySelector('input')
    input.value = s.dailyLimit
    const error = label.lastChild
    fields.set(s.id,{input,error,limit:s.dailyLimit,used:s.used})
    input.oninput = () => {
      input.removeAttribute('aria-invalid')
      error.textContent = ''
      $('problem').textContent = ''
      previewChanges()
    }
    $('inputs').append(label)
  }
  previewChanges()
  dialog.showModal()
}
$('limits').onsubmit = event => {
  event.preventDefault()
  if (pending || $('save').disabled) return
  for (const field of fields.values()) {
    if (!field.input.validity.valid) return invalid(field,'Enter an integer from 0 to 1,000,000.')
  }
  sync(changes())
}
dialog.oncancel = event => { if (pending) event.preventDefault() }
$('cancel').onclick = () => dialog.close()

async function sync(limits) {
  if (pending || (!limits && document.hidden)) return
  pending = true
  $('save').disabled = true
  $('refresh').disabled = $('edit').disabled = true
  $('notice').textContent = ''
  if (limits) {
    $('problem').textContent = ''
    for (const control of $('limits').elements) control.disabled = true
  }
  const controller = new AbortController()
  const timer = setTimeout(()=>controller.abort(),10000)
  try {
    const response = await fetch('/api/budget',{
      signal:controller.signal,
      method:limits?'PATCH':'GET',
      headers:limits?{'Content-Type':'application/json'}:{},
      body:limits?JSON.stringify({limits}):undefined
    })
    if (response.status === 404) throw {code:'missing'}
    const data = await response.json()
    if (!response.ok) throw data.error || {}
    draw(data)
    $('error').textContent = ''
    if (limits) {
      dialog.close()
      $('notice').textContent = 'Limits saved'
    }
  } catch (error) {
    const detail = errors[error.code] || (error.code && error.message) || 'Check your connection.'
    if (limits) {
      $('problem').textContent = 'Save not confirmed. '+detail
      const field = fields.get(error.field)
      if (field) {
        field.input.disabled = false
        invalid(field,error.message || detail)
      }
    } else {
      $('error').textContent = 'Could not load. '+detail+(report?' Showing previous usage.':'')
      if (!report) $('reset').textContent = 'No usage data'
    }
  } finally {
    clearTimeout(timer)
    pending = false
    $('refresh').disabled = false
    $('edit').disabled = !report
    if (limits) for (const control of $('limits').elements) control.disabled = false
    if (dialog.open) previewChanges()
  }
}
$('refresh').onclick = () => sync()
document.addEventListener('visibilitychange',()=>{ if (!document.hidden) sync() })
setInterval(countdown,1000)
setInterval(()=>sync(),45000)
sync()
