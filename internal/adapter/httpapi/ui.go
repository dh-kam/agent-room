package httpapi

// Web UI (batch 5): Attention Inbox first, then board + agent cards,
// timeline, quota strip. All dynamic text goes through esc() or textContent.
const UIHTML = `<!doctype html><meta charset=utf-8><title>agent messenger</title>
<style>
body{font-family:system-ui;margin:0;background:#f6f7f9;color:#222}
header{display:flex;gap:8px;align-items:center;padding:10px 16px;background:#fff;border-bottom:1px solid #ddd;flex-wrap:wrap}
header b{font-size:18px}input,button,select{font:inherit;padding:6px 10px;border:1px solid #ccc;border-radius:8px}
button{background:#2456c8;color:#fff;border:0;cursor:pointer}button.ghost{background:#eef;color:#2456c8}
#quotas{display:flex;gap:10px;padding:10px 16px;overflow-x:auto}
.quota{min-width:200px;background:#fff;border:1px solid #ddd;border-radius:10px;padding:8px 12px}
main{display:grid;grid-template-columns:minmax(0,13fr) minmax(300px,7fr);gap:14px;padding:0 16px 16px;align-items:start}
section{background:#fff;border:1px solid #ddd;border-radius:12px;padding:14px;margin-bottom:14px}
h2{margin:0 0 10px;font-size:16px}.empty{color:#888}
.att{border-left:4px solid #ca3;padding:8px 10px;margin:8px 0;background:#fffaf0;border-radius:0 8px 8px 0}
.att.high{border-color:#d33;background:#fff3f3}.att .kind{font-size:12px;color:#888}
#board{display:flex;gap:10px;overflow-x:auto}.col{min-width:190px;background:#f6f7f9;border-radius:10px;padding:8px}
.col h3{margin:2px 0 8px;font-size:13px;color:#555}
.task{background:#fff;border:1px solid #ddd;border-radius:8px;padding:8px;margin:8px 0}
.task button{padding:2px 8px;font-size:12px;margin:4px 4px 0 0}
bar{display:block;height:6px;background:#eee;border-radius:3px;margin:6px 0}bar i{display:block;height:6px;background:#4a7;border-radius:3px}
#agents{display:flex;gap:10px;flex-wrap:wrap}.agent{border:1px solid #ddd;border-radius:10px;padding:8px 12px;min-width:160px}
.dot{display:inline-block;width:8px;height:8px;border-radius:50%;background:#bbb;margin-right:6px}.dot.on{background:#4a7}
#room{max-height:55vh;overflow:auto}.msg{margin:6px 0}.who{font-weight:600}.when{color:#999;font-size:12px}
.bubble{background:#f0f4ff;border:1px solid #d7e0f5;border-radius:12px;padding:8px 12px;margin:8px 0}
.bubble.dm{background:#fff4e5;border-color:#f0dcbb}.bubble .summary{margin:4px 0;white-space:pre-wrap;word-break:break-word}
.bubble .meta{color:#888;font-size:12px}.bubble .expand{padding:2px 10px;font-size:12px;margin-top:4px}
.md{margin-top:8px;border-top:1px dashed #ccd;padding-top:8px;word-break:break-word}
.md h1{font-size:20px}.md h2{font-size:17px}.md h3{font-size:15px}.md p{margin:6px 0}
.md code{background:#e8e8e8;border-radius:4px;padding:1px 5px;font-size:13px}
.md pre{background:#1e2430;color:#e6e6e6;border-radius:8px;padding:12px;overflow:auto}
.md pre code{background:none;color:inherit;padding:0}
.md blockquote{border-left:3px solid #ccd;margin:6px 0;padding:2px 10px;color:#555}
.codeblock{position:relative}.codeblock .copy{position:absolute;top:6px;right:6px;padding:2px 8px;font-size:12px}
.mstatus{color:#888;font-size:12px;margin:2px 0 8px}.badge{display:inline-block;background:#eef;border-radius:10px;padding:1px 8px;margin-right:4px}
.mstatus button{background:none;color:#888;border:0;padding:0 2px;cursor:pointer;font-size:13px}
#composer{display:flex;gap:8px;margin-top:10px}#composer input{flex:1}
@media(max-width:900px){main{grid-template-columns:1fr}}
</style>
<header><b>🐻 agent messenger</b>
<input id=ws placeholder="workspace" size=14>
<input id=token type=password placeholder="token" size=28>
<button id=connect>연결</button><span id=status class=empty></span></header>
<div id=quotas></div>
<main>
<div>
<section><h2>⚠️ Attention Inbox <span id=attcount></span></h2><div id=attention></div></section>
<section><h2>작업 보드</h2><div id=board></div>
<div id=composer><input id=newtask placeholder="새 작업 제목"><button id=addtask>작업 추가</button></div></section>
<section><h2>에이전트</h2><div id=agents></div></section>
</div>
<section><h2>단체방</h2><div id=room></div>
<div id=composer><input id=text placeholder="메시지 (@이름 멘션, DM은 /dm 이름 내용)"><button id=send>보내기</button></div></section>
</main>
<script>
var $=function(id){return document.getElementById(id)};
var esc=function(s){return String(s==null?'':s).replace(/[&<>"']/g,function(c){return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]})};
$('ws').value=localStorage.ws||'demo';$('token').value=localStorage.token||'';
var cursor=0,timer=null,tasksById={},seen={},streamAbort=null,streamGen=0;
var FLOW={draft:['ready'],ready:['claimed','blocked'],claimed:['working','ready','blocked','input_required'],
working:['submitted','blocked','ready','input_required'],submitted:['in_review','working'],
in_review:['done','working'],blocked:['ready','working'],input_required:['working','ready','blocked'],done:[]};

// __MD_START__
// Lightweight Markdown renderer (batch 7): no CDN. Input is escaped first,
// so raw HTML in a message can never become live markup.
function mdInline(s){
var codes=[];
s=s.replace(/\x60([^\x60]+)\x60/g,function(m,c){codes.push(c);return '\u0001'+(codes.length-1)+'\u0002'});
s=s.replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+|mailto:[^\s)]+|#[^\s)]*)\)/g,'<a href="$2" target="_blank" rel="noopener noreferrer">$1</a>');
s=s.replace(/\*\*([^*]+)\*\*/g,'<strong>$1</strong>');
s=s.replace(/~~([^~]+)~~/g,'<del>$1</del>');
s=s.replace(/(^|[^*])\*([^*\n]+)\*/g,'$1<em>$2</em>');
s=s.replace(/\u0001(\d+)\u0002/g,function(m,i){return '<code>'+codes[Number(i)]+'</code>'});
return s}
function renderMarkdown(src){
var lines=String(src==null?'':src).replace(/\r\n/g,'\n').split('\n'),out=[],buf=[],i=0;
function para(){if(buf.length){out.push('<p>'+buf.map(function(l){return mdInline(esc(l))}).join('<br>')+'</p>');buf=[]}}
while(i<lines.length){var line=lines[i];
if(/^\s*\x60\x60\x60/.test(line)){para();var code=[];i++;
while(i<lines.length&&!/^\s*\x60\x60\x60\s*$/.test(lines[i])){code.push(lines[i]);i++}
i++;out.push('<div class=codeblock><button class="ghost copy" type=button>복사</button><pre><code>'+esc(code.join('\n'))+'</code></pre></div>');continue}
var h=line.match(/^(#{1,6})\s+(.*)$/);
if(h){para();out.push('<h'+h[1].length+'>'+mdInline(esc(h[2]))+'</h'+h[1].length+'>');i++;continue}
if(/^\s*(-{3,}|\*{3,})\s*$/.test(line)){para();out.push('<hr>');i++;continue}
if(/^\s*[-*]\s+/.test(line)){para();var items=[];
while(i<lines.length&&/^\s*[-*]\s+/.test(lines[i])){items.push('<li>'+mdInline(esc(lines[i].replace(/^\s*[-*]\s+/,'')))+'</li>');i++}
out.push('<ul>'+items.join('')+'</ul>');continue}
if(/^\s*\d+[.)]\s+/.test(line)){para();var oitems=[];
while(i<lines.length&&/^\s*\d+[.)]\s+/.test(lines[i])){oitems.push('<li>'+mdInline(esc(lines[i].replace(/^\s*\d+[.)]\s+/,'')))+'</li>');i++}
out.push('<ol>'+oitems.join('')+'</ol>');continue}
if(/^\s*>\s?/.test(line)){para();var q=[];
while(i<lines.length&&/^\s*>\s?/.test(lines[i])){q.push(mdInline(esc(lines[i].replace(/^\s*>\s?/,''))));i++}
out.push('<blockquote>'+q.join('<br>')+'</blockquote>');continue}
if(line.trim()===''){para();i++;continue}
buf.push(line);i++}
para();return out.join('')}
// __MD_END__
function appendMessage(e){
if(seen[e.seq])return;seen[e.seq]=true;
var div=document.createElement('div');div.className='msg bubble'+(e.payload.to?' dm':'');
var head=document.createElement('div');
var who=document.createElement('span');who.className='who';
who.textContent=e.payload.to?(e.author+' → '+e.payload.to+' (DM)'):e.author;
var when=document.createElement('span');when.className='when';when.textContent=' '+ago(e.ts);
head.appendChild(who);head.appendChild(when);
if(e.line_count>1||e.has_code){var meta=document.createElement('span');meta.className='meta';
meta.textContent=' · '+(e.line_count||1)+'줄'+(e.has_code?' · 코드 포함':'');head.appendChild(meta)}
div.appendChild(head);
var sum=document.createElement('div');sum.className='summary';
sum.textContent=e.summary||String(e.payload.text||'').split('\n')[0];div.appendChild(sum);
if(e.expandable){var btn=document.createElement('button');btn.className='ghost expand';btn.textContent='펼쳐서 전체 보기';
var full=document.createElement('div');full.className='md';full.style.display='none';var rendered=false;
btn.onclick=function(){if(!rendered){full.innerHTML=renderMarkdown(e.payload.text);rendered=true}
var open=full.style.display==='none';full.style.display=open?'block':'none';
btn.textContent=open?'접기':'펼쳐서 전체 보기'};
div.appendChild(btn);div.appendChild(full)}
var st=document.createElement('div');st.className='mstatus';st.id='mstatus-'+e.seq;div.appendChild(st);
$('room').appendChild(div);$('room').scrollTop=1e9}
document.addEventListener('click',function(ev){
var b=ev.target;if(!b.classList||!b.classList.contains('copy'))return;
var code=b.parentNode.querySelector('code');if(!code)return;
var done=function(){b.textContent='복사됨';setTimeout(function(){b.textContent='복사'},1500)};
if(navigator.clipboard&&navigator.clipboard.writeText){navigator.clipboard.writeText(code.textContent).then(done,done)}
else{var ta=document.createElement('textarea');ta.value=code.textContent;document.body.appendChild(ta);
ta.select();try{document.execCommand('copy')}catch(e){}ta.remove();done()}});
function startStream(after,gen){
if(!window.fetch||!window.ReadableStream)return;
streamAbort=new AbortController();
fetch('/api/events?workspace='+encodeURIComponent($('ws').value)+'&after='+after,
{headers:{Authorization:'Bearer '+$('token').value},signal:streamAbort.signal})
.then(function(r){if(!r.ok||!r.body)throw new Error(r.status);
$('status').textContent='스트리밍 연결됨 · '+$('ws').value;
var reader=r.body.getReader(),dec=new TextDecoder(),buf='';
function pump(){return reader.read().then(function(res){
if(gen!==streamGen)return;
if(res.done)throw new Error('closed');
buf+=dec.decode(res.value,{stream:true});
var parts=buf.split('\n\n');buf=parts.pop();
parts.forEach(function(block){block.split('\n').forEach(function(line){
if(line.indexOf('data: ')!==0)return;
try{var e=JSON.parse(line.slice(6));if(e.type==='message')appendMessage(e)}catch(err){}})});
return pump()})}
return pump()})
.catch(function(e){if(gen!==streamGen)return;
$('status').textContent='폴링 중 (스트리밍 재연결 대기) · '+$('ws').value;
setTimeout(function(){if(gen===streamGen)startStream(cursor,gen)},3000)})}

function headers(){return {Authorization:'Bearer '+$('token').value,'Content-Type':'application/json'}}
function post(path,body){body.workspace=$('ws').value;
return fetch(path,{method:'POST',headers:headers(),body:JSON.stringify(body)}).then(function(r){return r.json()})}
function ago(ts){var s=Math.max(0,Math.round(Date.now()/1000-ts));
if(s<60)return s+'초 전';if(s<3600)return Math.round(s/60)+'분 전';return Math.round(s/3600)+'시간 전'}
function renderAttention(items){
$('attcount').textContent=items.length?'('+items.length+')':'';
$('attention').innerHTML=items.length?items.map(function(a){
return '<div class="att '+esc(a.severity)+'"><div class=kind>'+esc(a.kind)+' · '+esc(a.severity)+'</div><b>'+esc(a.title)+'</b><div>'+esc(a.detail)+'</div></div>'}).join('')
:'<div class=empty>기다리는 사람 없음 🎉</div>'}
function renderBoard(d){
tasksById={};d.tasks.forEach(function(t){tasksById[t.id]=t});
$('board').innerHTML=d.board.order.map(function(status){
var cards=(d.board.task_ids[status]||[]).map(function(id){var t=tasksById[id];if(!t)return '';
var btns=(FLOW[t.status]||[]).map(function(s){
return '<button class=ghost data-task="'+esc(t.id)+'" data-status="'+esc(s)+'">'+esc(s)+'</button>'}).join('');
return '<div class=task><b>'+esc(t.title)+'</b><div>'+esc(t.assignee||'담당 없음')+' · '+t.progress+'%</div><bar><i style="width:'+t.progress+'%"></i></bar>'+btns+'</div>'}).join('');
return '<div class=col><h3>'+esc(status)+' ('+d.board.counts[status]+')</h3>'+(cards||'<div class=empty>없음</div>')+'</div>'}).join('');
Array.prototype.forEach.call(document.querySelectorAll('[data-task]'),function(b){
b.onclick=function(){post('/api/task',{action:'update',task_id:b.dataset.task,status:b.dataset.status,note:'web ui'}).then(tick)}})}
function renderAgents(agents){
$('agents').innerHTML=agents.length?agents.map(function(a){
var on=Date.now()/1000-a.last_seen<120;
return '<div class=agent><span class="dot'+(on?' on':'')+'"></span><b>'+esc(a.agent)+'</b>'+(a.machine?' <span class=empty>@'+esc(a.machine)+'</span>':'')+'<div>'+ago(a.last_seen)+' · 진행 '+(a.active_tasks||0)+'개</div><div class=empty>'+esc((a.task_ids||[]).join(', '))+'</div></div>'}).join('')
:'<div class=empty>아직 없음</div>'}
function renderQuotas(quotas){
$('quotas').innerHTML=(quotas||[]).length?quotas.map(function(q){
var label=q.state==='unknown'?'알 수 없음':(q.remaining_percent!=null?q.remaining_percent+'% 남음':'');
var width=q.state==='unknown'?0:(q.percent||0);
var color=q.state==='unknown'?'#bbb':(q.state==='exhausted'?'#d33':(q.stale?'#ca3':'#4a7'));
return '<div class=quota><b>'+esc(q.tool)+'</b> '+esc(q.profile)+' · '+esc(q.pool)+'<div>'+esc(label)+(q.state==='exhausted'?' (소진)':'')+(q.stale?' · 오래된 값':'')+'</div>'+(q.reset_at?'<div class=empty>초기화 '+esc(q.reset_at)+'</div>':'')+'<bar><i style="width:'+width+'%;background:'+color+'"></i></bar></div>'}).join('')
:'<div class=empty>쿼터 아직 수집 없음</div>'}
function renderMsgStatus(status){
Object.keys(status).forEach(function(seq){var el=$('mstatus-'+seq);if(!el)return;
var st=status[seq];
var badges=(st.reactions||[]).map(function(r){
return '<span class=badge>'+esc(r.reaction)+' '+r.count+' ('+esc(r.agents.join(', '))+')</span>'}).join('');
var read=st.readers.length?'읽음: '+esc(st.readers.join(', ')):'아직 안 읽음';
var unread=st.unreaders.length?' · 안 읽음: '+esc(st.unreaders.join(', ')):'';
var btns=['👀','🔄','✅','❓'].map(function(r){
return '<button data-seq="'+seq+'" data-reaction="'+r+'" title="반응">'+r+'</button>'}).join('');
el.innerHTML=badges+read+unread+' '+btns});
Array.prototype.forEach.call(document.querySelectorAll('[data-reaction]'),function(b){
b.onclick=function(){post('/api/react',{seq:Number(b.dataset.seq),reaction:b.dataset.reaction}).then(tick)}})}
function tick(){
return fetch('/api/sync?workspace='+encodeURIComponent($('ws').value)+'&after='+cursor,{headers:headers()})
.then(function(r){if(!r.ok)throw new Error(r.status);return r.json()})
.then(function(d){cursor=d.cursor;$('status').textContent='연결됨 · '+$('ws').value;
d.events.forEach(function(e){if(e.type==='message')appendMessage(e)});
renderMsgStatus(d.message_status||{});
renderAttention(d.attention||[]);renderBoard(d);renderAgents(d.agents);renderQuotas(d.quotas)})
.catch(function(e){$('status').textContent='연결 실패 ('+e.message+') — 토큰/workspace 확인'})}
function connect(){localStorage.ws=$('ws').value;localStorage.token=$('token').value;
cursor=0;seen={};$('room').innerHTML='';var gen=++streamGen;
if(streamAbort)streamAbort.abort();
tick().then(function(){if(gen===streamGen)startStream(cursor,gen)});
clearInterval(timer);timer=setInterval(tick,2000)}
$('connect').onclick=connect;
$('send').onclick=function(){var text=$('text').value.trim();if(!text)return;
var dm=text.match(/^\/dm\s+([\w.-]+)\s+([\s\S]+)$/);
var body=dm?{text:dm[2],to:dm[1]}:{text:text,mentions:(text.match(/@([\w.-]+)/g)||[]).map(function(m){return m.slice(1)})};
post('/api/post',body).then(function(){$('text').value='';tick()})};
$('text').onkeydown=function(e){if(e.key==='Enter')$('send').click()};
$('addtask').onclick=function(){var title=$('newtask').value.trim();if(!title)return;
post('/api/task',{action:'create',title:title}).then(function(){$('newtask').value='';tick()})};
if($('token').value)connect();
</script>`
