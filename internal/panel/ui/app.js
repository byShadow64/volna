'use strict';

const $ = id => document.getElementById(id);
const token = location.hash.slice(1) || sessionStorage.getItem('volna');
if (token) sessionStorage.setItem('volna', token);
history.replaceState(null, '', '/');

const services = ['youtube', 'discord'];
const labels = {youtube: 'YouTube', discord: 'Discord'};
const hosts = {youtube: ['www.youtube.com','i.ytimg.com'], discord: ['discord.com','cdn.discordapp.com']};
let state, isNative = true, pending = false, disposed = false;
let error = '', lastReport = '', inspected = 0;
const selected = () => services.filter(id => $(id).checked);
const smart = id => id==='smart-browser'||id==='smart-system';
const activeNative = id => id==='smart-browser'||state.Native.some(opt => opt.id === id);
let tuneRequested=false, plan, scope='browser', dnsVisible=false;
const providers = {off:'Не менять',auto:'Авто',google:'Google',cloudflare:'Cloudflare',quad9:'Quad9'};
const zones = () => Object.fromEntries(state.categories.map(c=>[c.id,$('zone-'+c.id).value]).filter(([,v])=>v!=='off'));
const routeText = p => p.services.map(id=>labels[id]+' · '+(p.routes[id]==='direct'?'напрямую':nameOf(p.routes[id]))).join('     /     ');
const eligible = () => plan && activeNative(plan.profile)===isNative && selected().sort().join() === [...plan.services].sort().join();
const options = () => isNative ? state.Native : state.System;
const nameOf = id => smart(id) ? 'Автонастройка' : ({'verify-direct':'Повтор без профиля','verify-previous':'Прежний профиль',direct:'Без профиля'})[id] || [...state.Native,...state.System].find(opt => opt.id===id)?.name || id;
const node = (tag, cls, text) => {
  const el = document.createElement(tag);
  if (cls) el.className = cls;
  if (text != null) el.textContent = text;
  return el;
};

function icon(id) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  const use = document.createElementNS(svg.namespaceURI, 'use');
  use.setAttribute('href', '#' + id);
  svg.append(use);
  return svg;
}

function waves() {
  for (let i=0; i<57; i++) {
    const t=i/56;
    const curve = document.createElementNS('http://www.w3.org/2000/svg','path');
    curve.setAttribute('d',`M 194 ${186+80*t} C 363 ${246-165*t} 442 ${27+335*t} 621 ${138-51*t} S 827 ${-59+390*t} 1082 ${178-200*t}`);
    curve.setAttribute('opacity', String(.74 - t*.43));
    $('waves').append(curve);
  }
}

function theme(dark) {
  document.documentElement.classList.toggle('dark',dark);
  $('theme').replaceChildren(icon(dark ? 'sun' : 'moon'));
}
theme(matchMedia('(prefers-color-scheme: dark)').matches);
$('theme').onclick = () => theme(!document.documentElement.classList.contains('dark'));
$('helpButton').onclick = $('how').onclick = () => $('helpDialog').showModal();
$('exitButton').onclick = () => $('exitDialog').showModal();
$('stay').onclick = () => $('exitDialog').close();
$('quit').onclick = () => { $('exitDialog').close(); act('quit'); };
waves();

function choose(native, profile) {
  isNative = native;
  $('profile').replaceChildren(...options().map(opt => new Option(opt.name,opt.id)));
  if (eligible()) $('profile').append(new Option('Автонастройка',plan.profile));
  if (profile && [...$('profile').options].some(opt=>opt.value===profile)) $('profile').value=profile;
  render();
}

function controls() {
  const busy = !!state.busy || pending;
  const active = state.active;
  const canStart = isNative || state.supported && state.ready;
  const changed = active && (active.profile !== $('profile').value ||
    [...active.services].sort().join() !== selected().sort().join());
  const invalid = !selected().length;
  $('native').setAttribute('aria-pressed',String(isNative));
  $('system').setAttribute('aria-pressed',String(!isNative));
  $('status').textContent = state.busy==='tune' ? 'Автонастройка' : state.busy==='compare'?'Сравнение':active?'Профиль активен':state.scope?'DNS активен':'Отключено';
  $('hero').classList.toggle('on',!!active);
  const browserMode = active ? activeNative(active.profile) : isNative;
  $('modeName').textContent = browserMode ? 'Встроенный режим' : 'Системный режим';
  $('subtitle').textContent = active
    ? active.routes?routeText(active):[nameOf(active.profile),...active.services.map(id=>labels[id])].join('  ·  ')
    : isNative ? 'Для отдельного окна браузера без установки драйвера.'
      : 'Для приложений Windows и голосовой связи Discord.';
  let action = active && (!changed || !canStart || invalid) ? 'stop' : 'start';
  if (!active && !canStart) action = 'install';
  $('powerButton').dataset.action = action;
  $('powerButton').querySelector('b').textContent = ({stop:'Остановить',install:'Установить',start:active?'Применить':'Включить'})[action];
  $('powerButton').disabled = busy || (action === 'install' && !state.supported) || (action === 'start' && invalid);
  $('powerButton').querySelector('use').setAttribute('href','#'+({install:'download',stop:'power',start:active?'ok':'power'})[action]);
  $('hint').textContent = options().find(opt => opt.id === $('profile').value)?.description || '';
  if (!isNative && !state.supported) {
    $('hint').textContent = state.windows ? 'Закройте Волну и запустите Volna.exe от имени администратора.' : 'Системный режим доступен в Windows 10 и 11 x64.';
  } else if (!isNative && !state.ready) {
    $('hint').textContent = active ? 'Остановите текущий профиль для установки zapret2.' :
      'Установите zapret2 '+state.engine+' с GitHub (9,5 МиБ) или из ZIP рядом с Volna.exe.';
  }
  if (smart($('profile').value) && eligible()) $('hint').textContent=routeText(plan);
  if (isNative && state.proxy) $('hint').textContent='Используется прокси из HTTPS_PROXY. Защищённый DNS недоступен.';
  for (const opt of $('profile').options) opt.disabled=opt.value==='secure' && state.proxy;
  $('tuneButton').disabled=busy || invalid || !canStart;
  for (const id of ['native','system','profile',...services]) $(id).disabled = busy;
  $('compareButton').disabled = busy || invalid || !canStart;
  $('checkButton').disabled = busy || invalid;
  $('downloadButton').disabled = !state.measurements?.length || busy;
  $('running').hidden = !state.pac;
  $('open').hidden = !state.windows || state.supported;
  $('open').disabled = $('copyPac').disabled = busy;
  $('pac').textContent = state.pac || '';
  $('running').querySelector('b').textContent = $('open').hidden ? 'Укажите PAC в отдельном профиле браузера' : 'Отдельное окно браузера';
  $('open').lastChild.textContent=active?'Открыть сайты':'Открыть браузер';
  $('referenceButton').disabled=busy || invalid || !!active || !!state.dns;
  $('referenceButton').title=state.dns?'Сначала отключите DNS Волны':active?'Сначала остановите профиль Волны':'Запомнить доступность и время отклика без Волны';
  const notice = error || state.error || state.progress || (dnsVisible ? state.message : invalid ? 'Выберите хотя бы один сервис.' :
    changed && canStart ? 'Нажмите «Применить», чтобы сменить настройки.' : state.message);
  $('notice').hidden = !notice;
  $('notice').classList.toggle('error',!!(state.error || error));
  $('notice').querySelector('span').textContent = notice;
  $('cancel').hidden = !['dns-test','tune','dns','check','compare','install','recover','reference'].includes(state.busy);
}

function resultRow(result) {
  const row = node('div','result');
  const mark = node('span','mark');
  let label = 'Нет замеров';
  if (result.ok != null) {
    mark.classList.add(result.ok ? 'good':'bad');
    mark.append(icon(result.ok ? 'ok':'close'));
    row.title = result.detail;
    if (result.attempts>1) row.title += ' · Самый медленный ответ '+(result.tailMs?result.tailMs+' мс':'—');
    label = result.ok ? result.ms+' мс' : result.detail.split(' · ').pop();
  } else mark.textContent = '–';
  const title=node('span','',result.host);
  if(result.attempts>1) title.append(node('small','trial',result.successes+' из '+result.attempts+' успешно'+(result.tailMs?' · до '+result.tailMs+' мс':'')));
  row.append(mark,title,node('span','',label));
  return row;
}

function metric(title,value) {
  const item=node('div');
  item.append(node('span','',title),node('b','',value));
  return item;
}

function results() {
  const list = state.measurements || [];
  const reference=state.reference;
  const key = JSON.stringify([list,state.best,state.busy,selected(),reference]);
  if (key === lastReport) return;
  lastReport = key;
  $('reference').hidden=!reference;
  if (reference) {
    const targets = list.length ? list[0].results.map(r=>r.host) : selected().flatMap(id=>hosts[id]);
    const same = JSON.stringify(reference.results.map(r=>r.host)) === JSON.stringify(targets);
    $('reference').textContent = same ? 'Контрольный замер · '+reference.passed+' из '+reference.total+(reference.passed?' · '+reference.medianMs+' мс':'') : 'Контрольный замер выполнен для других сервисов';
  }
  const area = $('results');
  area.replaceChildren();
  $('metrics').replaceChildren();
  if (list.length>1 || ['compare','tune'].includes(state.busy)) {
    for (const [i,m] of list.entries()) {
      const row = node('button','rank'+(m.profile===state.best?' selected':''),nameOf(m.profile));
      const score = node('span','score');
      for (let j=0;j<m.total;j++) score.append(node('i',j<m.passed?'good':''));
      score.append(document.createTextNode(' '+m.passed+'/'+m.total));
      row.append(score,node('span','',m.passed?m.medianMs+' мс':'—'));
      row.onclick = () => { inspected=i; lastReport=''; results(); area.querySelector('details').open=true; };
      area.append(row);
    }
    const selectedReport = list[inspected] || list[0];
    if (selectedReport) {
      const details=node('details');
      details.append(node('summary','','Адреса · '+nameOf(selectedReport.profile)), ...selectedReport.results.map(resultRow));
      area.append(details);
    }
    $('caption').textContent = smart(state.best) && state.plan ? routeText(state.plan) : !state.best ? 'Нажмите на строку для просмотра ответов и времени каждого адреса.'
      : state.best==='none' ? 'Ни один адрес не ответил стабильно. Проверьте подключение и DNS.'
      : state.best==='direct' ? 'Профили не дали устойчивого преимущества перед подключением без Волны.'
      : 'Рекомендуем профиль «'+nameOf(state.best)+'».';
    if (smart(state.best)) {
      const after=list.find(m=>m.profile===state.best);
      const before=list.find(m=>m.profile==='verify-direct');
      if (before && after) {
        const impact=node('div','impact');
        for (const id of state.plan.services) {
          const metricOf = report => {
            const rows=report.results.filter(r=>r.service===id);
            const good=rows.filter(r=>r.ok);
            const latency=good.length ? Math.round(good.reduce((s,r)=>s+r.ms,0)/good.length)+' мс' : '—';
            return rows.reduce((s,r)=>s+r.successes,0)+'/'+rows.reduce((s,r)=>s+r.attempts,0)+' · '+latency;
          };
          impact.append(node('b','',labels[id]),node('span','',metricOf(before)+' → '+metricOf(after)));
        }
        area.append(impact);
      }
    }
    if (state.best && !smart(state.best) && !['none','direct'].includes(state.best) && !state.busy) {
      const apply=node('button','small','Применить рекомендацию');
      apply.onclick = () => {
        for (const id of services) $(id).checked=state.tested.includes(id);
        choose(activeNative(state.best),state.best);
        act('start');
      };
      area.append(apply);
    }
    return;
  }
  const m=list[0];
  const metrics=node('div','metrics');
  const rows=m?.results || selected().flatMap(id=>hosts[id].map(host=>({host})));
  metrics.append(metric('Доступно', (m ? m.passed : '—') + ' из '+rows.length),
    metric('Медиана', m?.passed ? m.medianMs+' мс':'— мс'));
  $('metrics').append(metrics);
  area.append(...rows.map(resultRow));
  $('caption').textContent = m ? 'Последняя проверка · '+nameOf(m.profile)+'. Только HTTPS.' :
    'Проверка HTTPS не оценивает качество видео и звонков.';
}


function initDNS() {
  scope=state.scope || (state.supported?'windows':'browser');
  for(const [i,c] of state.categories.entries()){
    const line=node('div','dns-line');
    const badge=node('span','badge');
    badge.append(icon(['star','play','globe','pc','pulse'][i]));
    const meta=node('div'), label=node('label','',c.name);
    const select=node('select');
    select.id=label.htmlFor='zone-'+c.id;
    for (const [id,title] of Object.entries(providers)) select.append(new Option(title,id));
    select.value=state.dns?.[c.id]?.provider || 'off';
    select.onchange=render;
    const provider=node('small','provider');
    provider.id='answer-'+c.id;
    const domains=node('details');
    domains.append(node('summary','',c.examples),node('small','',c.domains.join(', ')));
    meta.append(label,domains,provider);
    line.append(badge,meta,select);
    $('dnsList').append(line);
  }
}

function displayDNS(){
  const busy=!!state.busy||pending;
  const windows=scope==='windows';
  $('dnsPage').hidden=!dnsVisible;
  $('dashboard').hidden=$('cards').hidden=dnsVisible;
  $('dashboardTab').setAttribute('aria-pressed',String(!dnsVisible));
  $('dnsTab').setAttribute('aria-pressed',String(dnsVisible));
  $('dnsTab').querySelector('i').hidden=!state.dns;
  $('dnsBrowser').setAttribute('aria-pressed',String(!windows));
  $('dnsWindows').setAttribute('aria-pressed',String(windows));
  $('scopeHint').textContent=windows
    ? state.supported?'Временные правила Windows будут действовать для выбранных доменов до выхода из Волны. Приложения со своим DNS могут их игнорировать.':'Для всей Windows закройте Волну и запустите Volna.exe от имени администратора.'
    : 'В отдельном окне Волны. После смены категорий закройте все такие окна и откройте заново.';
  for(const c of state.categories){
    const row=state.dns?.[c.id];
    const test=state.preview?.[c.id];
    $('answer-'+c.id).textContent=row? [providers[row.provider],row.ms+' мс',row.passed+'/'+row.total,state.scope==='windows'?'Windows':'Браузер'].join(' · '):'';
    if (test) $('answer-'+c.id).textContent+=(row?'  /  ':'')+'Проверка · '+providers[test.provider]+' · '+test.ms+' мс · '+test.passed+'/'+test.total;
    $('zone-'+c.id).disabled=busy;
  }
  $('dnsTest').disabled=busy || !Object.keys(zones()).length;
  $('dnsApply').disabled=busy || (windows&&!state.supported) || !Object.keys(zones()).length;
  $('dnsOff').disabled=busy || !state.dns;
  for (const id of ['dnsWindows','dnsBrowser','chooseAll']) $(id).disabled=busy;
}

function render() {
  displayDNS();
  controls();
  results();
}

async function request(action) {
  const headers={'X-Volna-Token':token};
  const init={headers};
  if (action) {
    headers['Content-Type']='application/json';
    init.method='POST';
    const profile=$('profile').value;
    const data={action,profile,services:selected()};
    if (smart(profile)&&eligible()) data.routes=plan.routes;
    if (action==='dns' || action==='dns-test') { data.dns=zones(); data.scope=scope; }
    init.body=JSON.stringify(data);
  }
  const res=await fetch(action?'/api/action':'/api/state',init);
  if (!res.ok) throw new Error(res.status===403 ? 'Откройте личную ссылку из консоли Волны.' : (await res.text()).trim());
  if (res.status===204) return;
  return res.json();
}

let generation=0, failedPolls=0;
function disconnected(message) {
  disposed=true;
  $('dashboard').hidden=false;
  $('dnsPage').hidden=$('cards').hidden=true;
  $('modeName').textContent='Локальная панель';
  $('pages').hidden=true;
  $('tuneButton').hidden=$('powerButton').hidden=true;
  $('status').textContent='Нет связи';
  $('subtitle').textContent=message;
  $('hero').classList.remove('on');
  $('running').hidden=$('notice').hidden=true;
  for (const b of document.querySelectorAll('main button, main select, main input,#exitButton')) b.disabled=true;
}
async function act(action) {
  if (pending || disposed || !state) return;
  pending=true;
  generation++;
  error='';
  if (action==='tune') tuneRequested=true;
  render();
  try {
    const next=await request(action);
    if (action==='quit') {
      disconnected('Можно закрыть эту вкладку.');
      $('status').textContent='Волна закрыта';
      return;
    }
    state=next;
    if (['compare','tune','check'].includes(action)) inspected=0;
    adoptPlan();
  } catch(e) { error=e.message; }
  finally { pending=false; if (!disposed) render(); }
}

function adoptPlan(){
  if (state.busy) return;
  const applied=tuneRequested && smart(state.best);
  tuneRequested=false;
  if (state.plan && (applied || JSON.stringify(state.plan)!==JSON.stringify(plan))){
    plan=state.plan;
    for(const id of services) $(id).checked=plan.services.includes(id);
    choose(activeNative(plan.profile),plan.profile);
  }
}

async function poll() {
  if (disposed) return;
  const current=generation;
  if (!pending) {
    try {
      const next=await request();
      if (current===generation) {
        failedPolls=0;
        const first=!state;
        state=next;
        if (first) {
          $('version').textContent='v'+state.version;
          initDNS();
          document.querySelector('main').inert=false;
          $('pages').inert=$('exitButton').inert=false;
          const sel=(state.busy?null:state.active) || state.Initial;
          plan=sel.routes?sel:state.plan;
          for (const id of services) $(id).checked=sel.services.includes(id);
          choose(activeNative(sel.profile),state.proxy && sel.profile==='secure' ? 'local':sel.profile);
        } else {adoptPlan();render();}
      }
    } catch(e) {
      if (current===generation && (!(e instanceof TypeError) || ++failedPolls>=3)) disconnected(e instanceof TypeError ? 'Откройте панель по ссылке из консоли Волны.' : e.message);
    }
  }
  if (!disposed) setTimeout(poll,state?.busy?430:1350);
}

$('native').onclick=()=>choose(true);
$('system').onclick=()=>choose(false);
$('profile').onchange=render;
for (const id of services) $(id).onchange=()=>choose(isNative,$('profile').value);
$('tuneButton').onclick=()=>act('tune');
$('dashboardTab').onclick=()=>{dnsVisible=false;render();};
$('dnsTab').onclick=()=>{dnsVisible=true;render();};
$('dnsBrowser').onclick=()=>{scope='browser';render();};
$('dnsWindows').onclick=()=>{scope='windows';render();};
$('chooseAll').onclick=()=>{for(const c of state.categories) $('zone-'+c.id).value='auto';render();};
$('dnsApply').onclick=()=>act('dns');
$('dnsTest').onclick=()=>act('dns-test');
$('dnsOff').onclick=()=>act('dns-off');
$('powerButton').onclick=()=>act($('powerButton').dataset.action);
$('checkButton').onclick=()=>act('check');
$('referenceButton').onclick=()=>act('reference');
$('compareButton').onclick=()=>act('compare');
$('cancel').onclick=()=>act('cancel');
$('open').onclick=()=>act('open');
$('copyPac').onclick=async()=>{
  try {
    await navigator.clipboard.writeText(state.pac);
    $('copyPac').textContent='Скопировано';
  }catch{
    const range=document.createRange();
    range.selectNodeContents($('pac'));
    window.getSelection().removeAllRanges();
    window.getSelection().addRange(range);
    $('copyPac').textContent='Нажмите Ctrl+C';
  }
  setTimeout(()=>$('copyPac').textContent='Копировать PAC',2400);
};
$('downloadButton').onclick=()=>{
  const {version,engine,tested,measurements,best,reference,plan:generated,dns,scope:appliedScope}=state;
  const blob=new Blob([JSON.stringify({version,engine,tested,measurements,best,reference,plan:generated,dns,scope:appliedScope},null,2)],{type:'application/json'});
  const a=node('a');
  a.href=URL.createObjectURL(blob);
  a.download='volna-report.json';
  a.click();
  setTimeout(()=>URL.revokeObjectURL(a.href),1000);
};
poll();
