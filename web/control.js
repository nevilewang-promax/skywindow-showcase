'use strict'
const $ = id => document.getElementById(id)
const show = (id, value) => { $(id).textContent = value }
const errors = {
  invalid_request:'Check the flight number, callsign or origin.',
  invalid_setting:'Enter a value within the range.',
  radius_outside_coverage:'Radius exceeds provider coverage.',
  forbidden:'Open this page from the local server.',
  unsupported_media_type:'Reload to update the request format.',
  settings_unavailable:'Could not save. Try again.',
  candidate_expired:'Flight expired. Search again.',
  live_track_unavailable:'Tracking is unavailable in live mode.'
}
async function request(path, data) {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), 8000)
  try {
    const response = await fetch('/api/' + path, {
      signal: controller.signal,
      method: !data ? 'GET' : path === 'settings' ? 'PATCH' : 'POST',
      headers: data ? {'Content-Type':'application/json'} : {},
      body: JSON.stringify(data)
    })
    const body = await response.json()
    if (!response.ok) throw body.error || {}
    return body
  } finally { clearTimeout(timer) }
}

const form = $('settings')
const fields = {
  radiusKm:['Search radius','Search for aircraft within this distance','km',0,20015],
  viewBearingDeg:['View direction','North is 0°, east is 90°','°',0,360],
  minDisplaySec:['Minimum display time','Set to 0 to allow immediate switching','s',0,600],
  switchPercent:['Switch threshold','How much closer a challenger must be','%',0,100],
  lastSeenSec:['Keep last position','Set to 0 to go straight to idle','s',0,3600],
  maxAgeSec:['Position lifetime','Older positions are marked stale','s',1,86400],
  pollIntervalSec:['Minimum poll interval','Auto waits at least 30 s when idle and 60 s overnight','s',10,3600]
}
for (const [key,[title,hint,unit,min,max]] of Object.entries(fields)) {
  const decimal = key === 'radiusKm' || key === 'viewBearingDeg'
  const row = document.createElement('label')
  row.className = 'row'
  row.innerHTML = '<span>'+title+'<small>'+hint+'</small></span><span class="value">'+
    '<input required type="number" name="'+key+'" min="'+min+'" max="'+max+
    '" inputmode="'+(decimal?'decimal':'numeric')+'" step="'+(decimal?'any':'1')+'">'+unit+'</span>'
  $(decimal?'basic':'advanced').append(row)
}
const controls = [...form.querySelectorAll('input')]
let original, saving = false
function changes() {
  const result = {}
  for (const input of controls) {
    const value = input.type === 'checkbox' ? input.checked : input.valueAsNumber
    if (value !== original[input.name]) result[input.name] = value
  }
  return result
}
function refreshForm() {
  for (const input of controls) input.disabled = saving || !original
  $('retry').hidden = saving || !!original
  $('save').disabled = saving || !original || !Object.keys(changes()).length
  show('save',saving && original ? 'Saving…' : 'Save settings')
  show('warning',form.maxAgeSec.valueAsNumber < form.pollIntervalSec.valueAsNumber ?
    'Positions may expire before the next poll.':'')
}
function problem(key, message) {
  const input = controls.find(field => field.name === key)
  if (input) {
    if (input.closest('details')) input.closest('details').open = true
    input.setAttribute('aria-invalid','true')
    input.focus()
  }
  show('problem',(fields[key] ? fields[key][0]+' · ' : '') + message)
}
async function syncSettings(patch) {
  if (saving) return
  saving = true
  show('problem','')
  refreshForm()
  try {
    original = await request('settings',patch)
    for (const input of controls) {
      input[input.type === 'checkbox'?'checked':'value'] = original[input.name]
    }
    show('saved',patch?'Saved':'')
  } catch (error) {
    saving = false
    refreshForm()
    problem(error.field,errors[error.code] || (patch?'Save not confirmed. Try again.':'Check the connection and server version.'))
  } finally {
    saving = false
    refreshForm()
  }
}
form.oninput = () => {
  show('saved','')
  show('problem','')
  for (const input of controls) input.removeAttribute('aria-invalid')
  refreshForm()
}
form.onsubmit = event => {
  event.preventDefault()
  if ($('save').disabled) return
  for (const [key,[,,unit,min,max]] of Object.entries(fields)) {
    const input = form.elements[key]
    if (key === 'radiusKm' && input.valueAsNumber <= 0) return problem(key,'Enter a radius above 0 and up to 20015.')
    if (key === 'viewBearingDeg' && input.valueAsNumber >= 360) return problem(key,'Enter an angle below 360°.')
    if (!input.validity.valid) return problem(key,'Enter '+min+'–'+max+' '+unit+(input.step==='1'?' (whole number)':''))
  }
  syncSettings(changes())
}
$('retry').onclick = () => syncSettings()
syncSettings()

const states = {loading:'Searching',live:'In flight',idle:'Idle',choose:'Choose a flight',
  not_found:'No match',waiting:'Waiting for position',last_seen:'Last seen',stale:'Stale position',unavailable:'No data'}
const feeds = {offline:'Feed offline',rate_limited:'Rate limited. Retrying shortly',error:'Feed unavailable',pending:'Connecting'}
const phases = {approaching:'Approaching',passing:'Passing now',departing:'Departing'}
const sectors = {
  'FRONT':['Ahead','↑'],'RIGHT FRONT':['Front right','↗'],'RIGHT':['Right','→'],
  'RIGHT BACK':['Rear right','↘'],'BACK':['Behind','↓'],'LEFT BACK':['Rear left','↙'],
  'LEFT':['Left','←'],'LEFT FRONT':['Front left','↖']
}
const dialog = document.querySelector('dialog')
let current, editing = false, optionsKey = '', busy = false, generation = 0, todayKey = '', serverOffsetMs = 0
async function loadToday() {
  try {
    const data = await request('today')
    if ($('today').open) loadDailyStats()
    show('todayCount', (data.count || 0) + ' aircraft')
    const list = $('todayList')
    list.replaceChildren()
    if (!data.aircraft || !data.aircraft.length) {
      const p = document.createElement('p')
      p.className = 'today-empty'
      p.textContent = 'No aircraft yet today'
      list.append(p)
      return
    }
    const fmt = date => new Date(date).toLocaleTimeString('en-GB',{timeZone:data.timezone,hour:'2-digit',minute:'2-digit',hour12:false})
    for (const item of data.aircraft) {
      const row = document.createElement('div')
      row.className = 'today-item'
      const main = document.createElement('div')
      main.className = 'today-main'
      const top = document.createElement('div')
      top.className = 'today-top'
      const label = item.flightNo || item.callsign || item.aircraftType || item.aircraftId
      const code = (item.callsign || item.flightNo || '').trim().toUpperCase().replace(/[^A-Z0-9]/g,'')
      const idEl = document.createElement(code ? 'a' : 'span')
      idEl.className = 'today-id'
      idEl.textContent = label
      if (code) {
        idEl.href = 'https://fr24.com/' + code
        idEl.target = '_blank'
        idEl.rel = 'noopener'
      }
      top.append(idEl)
      if (item.origin || item.destination) {
        const rt = document.createElement('span')
        rt.className = 'today-route'
        rt.textContent = (item.origin || '—') + ' → ' + (item.destination || '—')
        top.append(rt)
      }
      main.append(top)
      const subParts = [item.airline, item.aircraftType].filter(Boolean)
      if (subParts.length) {
        const sub = document.createElement('div')
        sub.className = 'today-sub'
        sub.textContent = subParts.join(' · ')
        main.append(sub)
      }
      const meta = document.createElement('div')
      meta.className = 'today-meta'
      const dist = document.createElement('div')
      dist.className = 'today-dist'
      dist.textContent = item.minDistanceKm.toFixed(1) + ' km'
      const at = document.createElement('div')
      at.className = 'today-at'
      at.textContent = fmt(item.seenAt)
      meta.append(dist, at)
      row.append(main, meta)
      list.append(row)
    }
  } catch {
    show('todayList', '')
    const p = document.createElement('p')
    p.className = 'today-empty'
    p.textContent = 'Could not load sightings'
    $('todayList').append(p)
  }
}
async function loadDailyStats() {
  try {
    const r = await request('report?period=daily')
    const closest = r.closestKm == null ? '' : ' · Closest ' + r.closestKm.toFixed(1) + ' km'
    const count = (n, label) => n + ' ' + label + (n === 1 ? '' : 's')
    show('dailyStats', [count(r.flights, 'flight'), count(r.airlines, 'airline'), count(r.aircraftTypes, 'type')].join(' · ') + closest)
  } catch {
    show('dailyStats', 'Daily statistics unavailable.')
  }
}

$('today').ontoggle = () => { if ($('today').open) loadToday() }
loadToday()
function metric(id, value, unit, decimals=0) {
  show(id,value == null ? '—' : value.toFixed(decimals))
  if (value != null) {
    const suffix = document.createElement('span')
    suffix.textContent = ' '+unit
    $(id).append(suffix)
  }
}
function modeControls() {
  const track = editing || current?.mode === 'track'
  $('search').hidden = !track
  $('track').setAttribute('aria-pressed',String(track))
  $('auto').setAttribute('aria-pressed',String(!track))
}
function renderRadar(c) {
  const a = c?.aircraft, p = a?.pass
  const visible = !!(a && p && (p.phase || p.relativeSector || (c.status === 'last_seen' && p.minDistanceKm != null)))
  $('radar').hidden = !visible
  if (!visible) return
  const phaseEl = $('radarPhase')
  let phaseLabel = '', phaseKey = p.phase || ''
  if (c.status === 'last_seen') {
    phaseLabel = 'Last seen'
    phaseKey = 'departing'
  } else if (p.inbound) {
    phaseLabel = 'Inbound'
    phaseKey = 'approaching'
  } else if (p.phase) {
    phaseLabel = phases[p.phase] || p.phase
  }
  phaseEl.hidden = !phaseLabel
  phaseEl.textContent = phaseLabel
  if (phaseKey) phaseEl.dataset.phase = phaseKey
  else phaseEl.removeAttribute('data-phase')

  const secInfo = p.relativeSector && c.status !== 'last_seen' ? sectors[p.relativeSector] : null
  show('radarDir', secInfo ? secInfo[1] + ' ' + secInfo[0] : (p.relativeSector && c.status !== 'last_seen' ? p.relativeSector : ''))

  let meta = ''
  if (p.closestAt && c.status !== 'last_seen' && p.phase !== 'departing') {
    const sec = Math.max(0, Math.round((Date.parse(p.closestAt) - (Date.now() + serverOffsetMs)) / 1000))
    const mmss = String(Math.floor(sec / 60)).padStart(2, '0') + ':' + String(sec % 60).padStart(2, '0')
    const head = sec > 0 ? 'Closest in ' + mmss : 'Passing now'
    meta = head + (p.closestDistanceKm != null ? ' · Estimated minimum ' + p.closestDistanceKm.toFixed(1) + ' km' : '')
  } else if ((c.status === 'last_seen' || p.phase === 'departing' || p.phase === 'passing') && p.minDistanceKm != null) {
    meta = 'Closest so far ' + p.minDistanceKm.toFixed(1) + ' km'
  } else if (p.closestDistanceKm != null) {
    meta = 'Estimated minimum ' + p.closestDistanceKm.toFixed(1) + ' km'
  }
  show('radarMeta', meta)
}
function render(c) {
  if (c.generatedAt) serverOffsetMs = Date.parse(c.generatedAt) - Date.now()
  const real = c.source === 'real'
  const a = c.aircraft, t = c.track, saver = c.screensaver
  const local = date => new Date(date).toLocaleTimeString('en-GB',{timeZone:c.timezone,hour12:false})
  $('examples').hidden = real
  $('live').hidden = !real
  show('searchHint', real
    ? 'Search worldwide by flight number (AY1337) or callsign (FIN3A).'
    : 'Try AY1337 to choose a flight, or SK1898 for a single match.')
  show('source',!real?'DEMO':c.reference==='HND'?'Live · HND':'Live')
  show('feed',feeds[c.feed] || '')
  show('status',(t?'Track':'Auto')+' · '+states[c.status])
  show('flight',a?.flightNo || t?.flightNo || a?.callsign || (a?'—':saver?'Quiet skies':states[c.status]))
  $('fr24').hidden = !a?.fr24Url
  if (a?.fr24Url) $('fr24').href = a.fr24Url
  else $('fr24').removeAttribute('href')
  show('route',a ? (a.origin?.code || '—')+'  →  '+(a.destination?.code || '—') :
    saver ? 'Today '+saver.aircraftToday+' aircraft' : t?.origin || '')
  show('time',a ? (c.status==='live'?'Updated ':'Last position ')+local(a.positionAt) :
    saver?.lastSeenAt ? 'Last sighting '+local(saver.lastSeenAt) : local(c.generatedAt))
  metric('distance',a?.distanceKm,'km',1)
  metric('height',a?.altitudeM,'m')
  metric('speed',a?.speedKmh,'km/h')
  if (t && (!current?.track || current.track.flightNo !== t.flightNo)) {
    $('search').elements.flightNo.value = t.flightNo
    $('search').elements.origin.value = t.origin || ''
  }
  const key = JSON.stringify([t,c.candidates])
  if (key !== optionsKey) {
    optionsKey = key
    $('options').replaceChildren()
    if (t) $('options').append(t.flightNo+' · '+states[c.status])
    for (const x of c.candidates) {
      const button = document.createElement('button')
      button.type = 'button'
      button.textContent = (x.origin || '—')+' → '+(x.destination || '—')+(real?' observed ':' ')+x.scheduledAt.slice(11,16)+' UTC'
      button.onclick = () => action('track',{flightId:x.flightId})
      $('options').append(button)
    }
  } else if (t) $('options').firstChild.textContent = t.flightNo+' · '+states[c.status]
  if (dialog.open && current?.revision !== c.revision) $('screen').src = '/display.png?v='+c.revision
  const nextTodayKey = JSON.stringify([saver?.aircraftToday ?? null, a?.aircraftId ?? null, a?.flightNo ?? null, a?.origin?.code ?? null])
  if (nextTodayKey !== todayKey) {
    todayKey = nextTodayKey
    loadToday()
  }
  current = c
  renderRadar(c)
  modeControls()
}
async function action(path,data) {
  if (busy) return
  busy = true
  generation++
  show('actionError','')
  const buttons = $('demo').querySelectorAll('button')
  buttons.forEach(b => b.disabled = true)
  try {
    const result = await request(path,data)
    editing = false
    render(result)
    show('connection','')
  } catch (error) {
    show('actionError',errors[error.code] || 'Check your connection and try again.')
  } finally {
    busy = false
    buttons.forEach(b => b.disabled = false)
  }
}
$('auto').onclick = () => {
  editing = false
  show('actionError','')
  if (current.mode === 'track') action('auto',{})
  else modeControls()
}
$('track').onclick = () => {
  editing = true
  modeControls()
  $('search').elements.flightNo.focus()
}
$('search').onsubmit = event => {
  event.preventDefault()
  const query = Object.fromEntries(new FormData(event.target))
  for (const key of Object.keys(query)) {
    query[key] = query[key].trim().toUpperCase()
    if (!query[key]) delete query[key]
  }
  if (!query.flightNo) return show('actionError','Enter a flight number.')
  action('track',query)
}
$('preview').onclick = () => {
  $('screen').src = '/display.png?v='+Date.now()
  dialog.showModal()
}
$('close').onclick = () => dialog.close()
async function poll() {
  const token = generation
  try {
    if (busy || document.hidden) return
    const result = await request('current')
    if (token !== generation) return
    render(result)
    show('connection','')
  } catch {
    if (token !== generation) return
    show('source','Offline')
    show('status','Reconnecting')
    show('connection','Connection lost. Data may be stale. Retrying…')
  } finally { setTimeout(poll,1500) }
}
poll()
setInterval(() => { if (current && !document.hidden) renderRadar(current) }, 1000)

const deviceButtons = [$('refreshDevice'), $('reconnectDevice')]
let deviceGeneration = 0, sendingDevice = false
function duration(sec) {
  if (sec == null) return '—'
  if (sec < 60) return sec+' s'
  if (sec < 3600) return Math.floor(sec/60)+' min'
  if (sec < 86400) return Math.floor(sec/3600)+' h '+Math.floor(sec%3600/60)+' min'
  return Math.floor(sec/86400)+' d '+Math.floor(sec%86400/3600)+' h'
}
function renderDevice(d) {
  const age = at => at ? duration(Math.max(0,Math.round((Date.parse(d.now)-Date.parse(at))/1000)))+' ago' : '—'
  show('deviceState',d.online ? 'Online' : d.seenAt ? 'Offline' : 'Not connected')
  $('deviceState').classList.toggle('online',d.online)
  show('battery',d.battery == null ? '—' : d.battery+'%')
  show('charging',d.charging == null ? '—' : d.charging ? 'Charging' : 'On battery')
  show('signal',d.signalDbm == null ? '—' : d.signalDbm+' dBm')
  show('uptime',duration(d.uptimeSec))
  show('lastSync',age(d.syncedAt))
  show('lastFull',age(d.fullAt))
  for (const b of deviceButtons) b.disabled = !!d.pending || !d.seenAt
  const hint = !d.seenAt ? 'Start the Kindle client to enable device controls.' :
    !d.online ? 'Last online '+age(d.seenAt)+'. Commands require a connection.' :
    'Reconnect downloads and refreshes the current image.'
  const result = d.pending ? (d.pending === 'refresh' ? 'Refresh' : 'Reconnect')+' awaiting confirmation.' :
    d.result === 'expired' ? 'Command expired.' : d.result === 'done' ? 'Command completed.' : ''
  show('deviceHint',result+hint)
}
async function loadDevice(action) {
  if (sendingDevice || (!action && document.hidden)) return
  const token = ++deviceGeneration
  if (action) {
    sendingDevice = true
    for (const b of deviceButtons) b.disabled = true
    show('deviceHint','Sending…')
  }
  try {
    if (action) await request('device',{action})
    const d = await request('device')
    if (token === deviceGeneration) renderDevice(d)
  } catch (e) {
    if (token !== deviceGeneration) return
    show('deviceState','Unknown')
    $('deviceState').classList.remove('online')
    for (const b of deviceButtons) b.disabled = true
    show('deviceHint',e.code === 'device_busy' ? 'A command is pending.' : 'Could not read device status. Retrying.')
  } finally { if (action) sendingDevice = false }
}
$('refreshDevice').onclick = () => loadDevice('refresh')
$('reconnectDevice').onclick = () => loadDevice('reconnect')
$('device').ontoggle = () => { if ($('device').open) loadDevice() }
async function pollDevice() {
  await loadDevice()
  setTimeout(pollDevice, $('device').open ? 4000 : 15000)
}
pollDevice()

async function loadUnlisted() {
  const box = $('unlistedList')
  try {
    const rows = await request('unlisted')
    box.replaceChildren()
    if (!rows.length) box.textContent = 'All known destinations have artwork.'
    for (const airport of rows) {
      const row = document.createElement('div')
      row.className = 'today-item'
      const name = document.createElement('b')
      name.textContent = airport.code
      const last = document.createElement('span')
      last.className = 'today-at'
      last.textContent = 'Last seen '+airport.lastDate
      row.append(name,last,airport.count+' sightings')
      box.append(row)
    }
  } catch {
    box.textContent = 'Reopen to retry.'
  }
}
$('unlisted').ontoggle = () => { if ($('unlisted').open) loadUnlisted() }
setInterval(() => { if (!document.hidden && $('unlisted').open) loadUnlisted() },60000)
