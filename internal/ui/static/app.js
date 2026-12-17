(function(){let e=document.createElement(`link`).relList;if(e&&e.supports&&e.supports(`modulepreload`))return;for(let e of document.querySelectorAll(`link[rel="modulepreload"]`))n(e);new MutationObserver(e=>{for(let t of e)if(t.type===`childList`)for(let e of t.addedNodes)e.tagName===`LINK`&&e.rel===`modulepreload`&&n(e)}).observe(document,{childList:!0,subtree:!0});function t(e){let t={};return e.integrity&&(t.integrity=e.integrity),e.referrerPolicy&&(t.referrerPolicy=e.referrerPolicy),e.crossOrigin===`use-credentials`?t.credentials=`include`:e.crossOrigin===`anonymous`?t.credentials=`omit`:t.credentials=`same-origin`,t}function n(e){if(e.ep)return;e.ep=!0;let n=t(e);fetch(e.href,n)}})();var e={xmlns:`http://www.w3.org/2000/svg`,width:24,height:24,viewBox:`0 0 24 24`,fill:`none`,stroke:`currentColor`,"stroke-width":2,"stroke-linecap":`round`,"stroke-linejoin":`round`},t=([e,n,r])=>{let i=document.createElementNS(`http://www.w3.org/2000/svg`,e);return Object.keys(n).forEach(e=>{i.setAttribute(e,String(n[e]))}),r?.length&&r.forEach(e=>{let n=t(e);i.appendChild(n)}),i},n=(n,r={})=>t([`svg`,{...e,...r},n]),r=(...e)=>e.filter((e,t,n)=>!!e&&e.trim()!==``&&n.indexOf(e)===t).join(` `).trim(),i=e=>{for(let t in e)if(t.startsWith(`aria-`)||t===`role`||t===`title`)return!0;return!1},a=e=>{let t=``,n=!1;for(let r of e){if(r===`-`||r===`_`||r<=` `){n=t.length>0;continue}t.length===0?t+=r.toLowerCase():t+=n?r.toUpperCase():r,n=!1}return t},o=e=>{let t=a(e);return t.charAt(0).toUpperCase()+t.slice(1)},s=e=>Array.from(e.attributes).reduce((e,t)=>(e[t.name]=t.value,e),{}),c=e=>typeof e==`string`?e:!e||!e.class?``:e.class&&typeof e.class==`string`?e.class.split(` `):e.class&&Array.isArray(e.class)?e.class:``,l=(t,{nameAttr:a,icons:l,attrs:u})=>{let d=t.getAttribute(a);if(d==null)return;let f=l[o(d)];if(!f)return console.warn(`${t.outerHTML} icon name was not found in the provided icons object.`);let p=s(t),m=i(p)?{}:{"aria-hidden":`true`},h={...e,"data-lucide":d,...m,...u,...p},g=c(p),_=c(u),ee=r(`lucide`,`lucide-${d}`,...g,..._);ee&&Object.assign(h,{class:ee});let te=n(f,h);return t.parentNode?.replaceChild(te,t)},u=[[`rect`,{width:`8`,height:`4`,x:`8`,y:`2`,rx:`1`,ry:`1`}],[`path`,{d:`M16 4h2a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h2`}],[`path`,{d:`m9 14 2 2 4-4`}]],d=[[`ellipse`,{cx:`12`,cy:`5`,rx:`9`,ry:`3`}],[`path`,{d:`M3 5V19A9 3 0 0 0 21 19V5`}],[`path`,{d:`M3 12A9 3 0 0 0 21 12`}]],f=[[`path`,{d:`M15 3h6v6`}],[`path`,{d:`M10 14 21 3`}],[`path`,{d:`M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6`}]],p=[[`path`,{d:`M15 6a9 9 0 0 0-9 9V3`}],[`circle`,{cx:`18`,cy:`6`,r:`3`}],[`circle`,{cx:`6`,cy:`18`,r:`3`}]],m=[[`rect`,{width:`7`,height:`7`,x:`3`,y:`3`,rx:`1`}],[`rect`,{width:`7`,height:`7`,x:`14`,y:`3`,rx:`1`}],[`rect`,{width:`7`,height:`7`,x:`14`,y:`14`,rx:`1`}],[`rect`,{width:`7`,height:`7`,x:`3`,y:`14`,rx:`1`}]],h=[[`path`,{d:`M9 17H7A5 5 0 0 1 7 7h2`}],[`path`,{d:`M15 7h2a5 5 0 1 1 0 10h-2`}],[`line`,{x1:`8`,x2:`16`,y1:`12`,y2:`12`}]],g=[[`path`,{d:`M13 5h8`}],[`path`,{d:`M13 12h8`}],[`path`,{d:`M13 19h8`}],[`path`,{d:`m3 17 2 2 4-4`}],[`path`,{d:`m3 7 2 2 4-4`}]],_=[[`path`,{d:`M4 5h16`}],[`path`,{d:`M4 12h16`}],[`path`,{d:`M4 19h16`}]],ee=[[`rect`,{x:`16`,y:`16`,width:`6`,height:`6`,rx:`1`}],[`rect`,{x:`2`,y:`16`,width:`6`,height:`6`,rx:`1`}],[`rect`,{x:`9`,y:`2`,width:`6`,height:`6`,rx:`1`}],[`path`,{d:`M5 16v-3a1 1 0 0 1 1-1h12a1 1 0 0 1 1 1v3`}],[`path`,{d:`M12 12V8`}]],te=[[`path`,{d:`M19.07 4.93A10 10 0 0 0 6.99 3.34`}],[`path`,{d:`M4 6h.01`}],[`path`,{d:`M2.29 9.62A10 10 0 1 0 21.31 8.35`}],[`path`,{d:`M16.24 7.76A6 6 0 1 0 8.23 16.67`}],[`path`,{d:`M12 18h.01`}],[`path`,{d:`M17.99 11.66A6 6 0 0 1 15.77 16.67`}],[`circle`,{cx:`12`,cy:`12`,r:`2`}],[`path`,{d:`m13.41 10.59 5.66-5.66`}]],ne=[[`path`,{d:`M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8`}],[`path`,{d:`M3 3v5h5`}],[`path`,{d:`M12 7v5l4 2`}]],re=[[`path`,{d:`M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z`}],[`path`,{d:`m9 12 2 2 4-4`}]],ie=[[`path`,{d:`M11.017 2.814a1 1 0 0 1 1.966 0l1.051 5.558a2 2 0 0 0 1.594 1.594l5.558 1.051a1 1 0 0 1 0 1.966l-5.558 1.051a2 2 0 0 0-1.594 1.594l-1.051 5.558a1 1 0 0 1-1.966 0l-1.051-5.558a2 2 0 0 0-1.594-1.594l-5.558-1.051a1 1 0 0 1 0-1.966l5.558-1.051a2 2 0 0 0 1.594-1.594z`}],[`path`,{d:`M20 2v4`}],[`path`,{d:`M22 4h-4`}],[`circle`,{cx:`4`,cy:`20`,r:`2`}]],ae=[[`rect`,{width:`8`,height:`8`,x:`3`,y:`3`,rx:`2`}],[`path`,{d:`M7 11v4a2 2 0 0 0 2 2h4`}],[`rect`,{width:`8`,height:`8`,x:`13`,y:`13`,rx:`2`}]],oe=[[`path`,{d:`M18 6 6 18`}],[`path`,{d:`m6 6 12 12`}]],se=({icons:e={},nameAttr:t=`data-lucide`,attrs:n={},root:r=document,inTemplates:i}={})=>{if(!Object.values(e).length)throw Error(`Please provide an icons object.
If you want to use all the icons you can import it like:
 \`import { createIcons, icons } from 'lucide';
lucide.createIcons({icons});\``);if(r===void 0)throw Error("`createIcons()` only works in a browser environment.");if(Array.from(r.querySelectorAll(`[${t}]`)).forEach(r=>l(r,{nameAttr:t,icons:e,attrs:n})),i&&Array.from(r.querySelectorAll(`template`)).forEach(r=>se({icons:e,nameAttr:t,attrs:n,root:r.content,inTemplates:i})),t===`data-lucide`){let t=r.querySelectorAll(`[icon-name]`);t.length>0&&(console.warn(`[Lucide] Some icons were found with the now deprecated icon-name attribute. These will still be replaced for backwards compatibility, but will no longer be supported in v1.0 and you should switch to data-lucide`),Array.from(t).forEach(t=>l(t,{nameAttr:`icon-name`,icons:e,attrs:n})))}};function ce(){return{activePanel:`overviewPanel`,selectedPartition:``,selectedSet:``,overview:null,detail:null,expandedAssetKey:``,expandedRolloutKeys:{},history:null,historyLoading:!1,historyError:``,rollouts:null,rolloutsLoading:!1,rolloutsError:``,rolloutExecutions:[],rolloutExecutionsLoading:!1,rolloutExecutionsError:``,flags:null,flagsLoading:!1,flagsError:``,catalog:null,topology:{zoom:1,nodePositions:{},selectedNodeId:``},activityDrawer:{intentName:``,data:null,loading:!1,error:``},historyOptions:{limit:10,since:``,until:``},refreshTimer:void 0,rolloutsRefreshTimer:void 0,fastRefreshUntil:0,refreshIntervalMs:2e4,diagnosticDetails:{}}}var le=`strata.displayProfile`,ue=`strata.displayKeys`;function de(){try{return localStorage.getItem(le)??``}catch{return``}}function fe(){let e=de();return!e||e===`canonical`?{}:{"X-Strata-Display-Profile":e,"X-Strata-Display-Keep-Canonical":`1`}}function pe(){try{let e=localStorage.getItem(ue);if(!e)return{};let t=JSON.parse(e);return t&&typeof t==`object`?t:{}}catch{return{}}}function me(e){return pe()[e]??e}async function he(e){try{if(!e||e===`canonical`){localStorage.removeItem(le),localStorage.removeItem(ue);return}localStorage.setItem(le,e);let t=await fetch(`/api/display-profiles/${encodeURIComponent(e)}`,{headers:{Accept:`application/json`}});if(!t.ok)return;let n=await t.json();n?.keys&&localStorage.setItem(ue,JSON.stringify(n.keys))}catch{}}function ge(){document.querySelectorAll(`[data-display-key]`).forEach(e=>{let t=e.dataset.displayKey;t&&(e.textContent=me(t))})}async function _e(){let e=document.getElementById(`displayProfileSelect`);if(!e)return;let t=document.createElement(`option`);t.value=`canonical`,t.textContent=`Canonical labels`,e.appendChild(t);try{let t=await fetch(`/api/display-profiles`,{headers:{Accept:`application/json`}});if(t.ok){let n=await t.json();for(let t of n.profiles??[]){let n=document.createElement(`option`);n.value=t.id,n.textContent=t.name||t.id,e.appendChild(n)}}}catch{}if(!de())try{let e=await fetch(`/api/display-profiles/effective`,{headers:{Accept:`application/json`}});if(e.ok){let t=await e.json();t.profile&&await he(t.profile)}}catch{}e.value=de()||`canonical`,e.addEventListener(`change`,()=>{he(e.value).finally(()=>window.location.reload())}),ge()}async function v(e,t){let n=await fetch(e,{headers:{Accept:`application/json`,...fe(),...t?.headers??{}},...t});if(!n.ok){let e=`HTTP ${n.status}`;try{let t=await n.json();e=t.error??t.message??e}catch{}throw Error(e)}return n.status===204?null:n.json()}function ve(e,t){let n=document.getElementById(e);n&&(n.textContent=String(t))}function ye(e){let t=document.getElementById(`syncIndicator`);t&&(t.textContent=e)}function y(e){return e.replace(/&/g,`&amp;`).replace(/</g,`&lt;`).replace(/>/g,`&gt;`).replace(/"/g,`&quot;`).replace(/'/g,`&#x27;`)}function b(e){return e.replace(/[^a-zA-Z0-9_-]/g,e=>`&#${e.charCodeAt(0)};`)}function x(e){return e.replace(/[-_]/g,` `).replace(/([a-z])([A-Z])/g,`$1 $2`).replace(/\b\w/g,e=>e.toUpperCase())}function be(e,t){return e.length<=t?e:`${e.slice(0,t-1)}…`}function S(e){if(!e||e===`0001-01-01T00:00:00Z`)return`—`;let t=new Date(e),n=Math.floor((Date.now()-t.getTime())/1e3);return n<60?`${n}s ago`:n<3600?`${Math.floor(n/60)}m ago`:n<86400?`${Math.floor(n/3600)}h ago`:t.toLocaleDateString(void 0,{month:`short`,day:`numeric`,year:`numeric`})}function xe(e){if(!e)return``;let t=new Date(e);if(Number.isNaN(t.getTime()))return``;let n=e=>String(e).padStart(2,`0`);return`${t.getFullYear()}-${n(t.getMonth()+1)}-${n(t.getDate())}T${n(t.getHours())}:${n(t.getMinutes())}`}function Se(e){let t=e.trim();if(!t)return``;let n=new Date(t);return Number.isNaN(n.getTime())?``:n.toISOString()}function C(e,t=`info`){let n=document.getElementById(`toastContainer`);if(!n)return;let r=document.createElement(`div`);r.className=`toast ${t} toast-${t}`,r.setAttribute(`role`,`status`),r.setAttribute(`aria-live`,`polite`),r.textContent=e,n.appendChild(r),requestAnimationFrame(()=>r.classList.add(`toast-visible`)),setTimeout(()=>{r.classList.remove(`toast-visible`),r.addEventListener(`transitionend`,()=>r.remove(),{once:!0}),setTimeout(()=>r.remove(),400)},3600)}var w={partition:`#F0E442`,intent:`#CC79A7`,runtime:`#0072B2`,config:`#009E73`,storage:`#56B4E9`,traffic:`#D55E00`,muted:`#8B949E`},Ce={healthy:`#00C369`,attention:`#FCB519`,failing:`#EE5F54`,pending:`#00ADE4`,drifted:`#FCB519`,"drifted-locked":`#F5A623`,neutral:`#566778`};function we(e){return e.kind===`partition`?200:e.kind===`intent`?230:220}function T(e){return e.kind===`partition`?76:72}function Te(e){let t=String(e.meta?.provider??``),n=String(e.meta?.resourceType??e.meta?.cfnType??``);if(t===`gcp`)return n.startsWith(`run.googleapis.com/`)?`runtime`:n.startsWith(`storage.googleapis.com/`)||n.startsWith(`file.googleapis.com/`)?`storage`:n.startsWith(`secretmanager.googleapis.com/`)?`config`:n.startsWith(`sqladmin.googleapis.com/`)?`traffic`:n.startsWith(`logging.googleapis.com/`)||n.startsWith(`monitoring.googleapis.com/`)?`logs`:n.startsWith(`compute.googleapis.com/`)||n.startsWith(`servicenetworking.googleapis.com/`)?`infra`:``;if(t===`kubernetes`)switch(n.toLowerCase()){case`deployment`:return`ecs`;case`ingress`:return`elb`;case`serviceaccount`:return`config`;case`persistentvolumeclaim`:return`storage`;case`networkpolicy`:return`infra`;default:return``}return n.startsWith(`AWS::ECS::`)?`ecs`:n.startsWith(`AWS::ElasticLoadBalancingV2::`)?`elb`:n.startsWith(`AWS::Lambda::`)?`lambda`:n.startsWith(`AWS::SQS::`)||n.startsWith(`AWS::SNS::`)||n.startsWith(`AWS::Events::`)?`messaging`:n.startsWith(`AWS::DynamoDB::`)||n.startsWith(`AWS::S3::`)?`storage`:n.startsWith(`AWS::Logs::`)?`logs`:n.startsWith(`AWS::EC2::`)||n.startsWith(`AWS::IAM::`)?`infra`:``}function Ee(e){let t=String(e??``),n=t.indexOf(`/`);return n<0?t:`${t.slice(0,n).replace(/\.googleapis\.com$/,``)} / ${t.slice(n+1)}`}function De(e){if(e.kind===`partition`)return w.partition;if(e.kind===`intent`)return w.intent;let t=Te(e);return t===`ecs`||t===`lambda`?w.runtime:t===`elb`||t===`messaging`?w.traffic:t===`storage`?w.storage:t===`logs`?w.config:t===`infra`?w.muted:{Compute:w.runtime,Volume:w.storage,Config:w.config,ObjectStore:w.storage,Database:w.traffic,SQLDatabase:w.traffic,LoadBalancer:w.traffic,Observability:w.config}[e.assetType??``]??w.muted}function Oe(e){if(e.kind===`partition`)return`◫`;if(e.kind===`intent`)return`⊞`;let t=Te(e);return t===`ecs`?`▣`:t===`elb`?`⇄`:t===`lambda`?`λ`:t===`messaging`?`✉`:t===`storage`?`⛁`:t===`logs`?`≡`:t===`infra`?`⬡`:{Compute:`⧖`,Volume:`⊠`,Config:`≡`,ObjectStore:`⬜`,Database:`⫿`,SQLDatabase:`⫿`,LoadBalancer:`⊷`,Observability:`◎`}[e.assetType??``]??`⬡`}function ke(e){if(e.kind===`partition`)return`${e.meta?.reconciliation??`manual`} reconcile · ${e.meta?.deletionPolicy??`orphan`} delete`;if(e.kind===`intent`)return e.meta?.target??e.displayStatus??`Intent`;let t=String(e.meta?.provider??``),n=String(e.meta?.resourceType??e.meta?.cfnType??``),r=String(e.meta?.physicalId??e.meta?.resourceName??``);if(t===`gcp`){let t=Ee(n),i=String(e.meta?.resourceName??r??``).split(`/`).filter(Boolean).pop()??``;return i?`${t} · ${be(i,30)}`:t}if(t===`kubernetes`){let t=String(e.meta?.location??``);return t?`${n} · ${t}`:n}if(n){let e=n.replace(/^AWS::/,``).replace(/::/g,` / `);return r?`${e} · ${be(r,38)}`:e}return`${e.assetType??`Asset`} · ${e.displayStatus??`Asset`}`}function Ae(e){return Ce[e.health??e.status??`neutral`]??Ce.neutral}var je=26,Me=300,Ne=40,Pe=50,Fe=110,Ie=320;function Le(e,t,n){let r=e.find(e=>e.kind===`partition`),i=e.filter(e=>e.kind===`intent`),a=e.filter(e=>e.kind===`asset`),o=new Map(e.map(e=>[e.id,e])),s={},c=[],l=new Map,u=(e,t)=>{l.has(e)||l.set(e,[]),l.get(e).push(t)};for(let e of a){let t=String(e.parentID??``);(!o.has(t)||t===e.id)&&(t=`intent:${e.intent}`),o.has(t)||(t=r?.id??``),u(t,e)}let d=new Map,f=new Set;function p(e){let t=d.get(e.id);if(t)return t;if(f.has(e.id))return{width:we(e),height:T(e)};f.add(e.id);let n=l.get(e.id)??[],r=we(e),i=T(e);if(n.length>0){let t=0,a=0;n.forEach((e,n)=>{let r=p(e);t+=r.height+(n>0?je:0),a=Math.max(a,r.width)}),r=Me+a,i=Math.max(T(e),t)}f.delete(e.id);let a={width:r,height:i};return d.set(e.id,a),a}for(let e of a)p(e);let m=[...new Set(i.map(e=>Number(e.level??1)))].sort((e,t)=>e-t),h=new Map,g=Ie;for(let e of m){let t=i.filter(t=>Number(t.level??1)===e),n=g,r=n+Me,a=0,o=t.map(e=>{let t=l.get(e.id)??[],n=0,r=0;return t.forEach((e,t)=>{let i=p(e);n+=i.height+(t>0?je:0),r=Math.max(r,i.width)}),a=Math.max(a,r),{intent:e,children:t,height:Math.max(T(e),n)}});h.set(e,{intentX:n,assetX:r,items:o}),g=r+a+Fe}let _=new Map;for(let e of t)e.kind!==`join`||!o.has(e.from)||(_.has(e.to)||_.set(e.to,[]),_.get(e.to).push(e.from));let ee=new Set;function te(e,t,n){if(ee.has(e.id))return;ee.add(e.id),s[e.id]={x:t,y:n};let r=l.get(e.id)??[],i=n;for(let e of r){let n=p(e);te(e,t+Me,i),i+=n.height+je}if(r.length>0){let r=p(e),i=String(e.meta?.resourceType??e.meta?.cfnType??``);c.push({id:e.id,label:i?i.replace(/^AWS::/,``).replace(/::/g,` `):e.label,x:t-14,y:n-30,width:r.width+28,height:r.height+44})}}m.forEach((e,t)=>{let n=h.get(e),r=n.items.slice().sort((e,t)=>{let n=e=>{let t=(_.get(e.intent.id)??[]).map(e=>s[e]?.y).filter(e=>typeof e==`number`);return t.length?t.reduce((e,t)=>e+t,0)/t.length:2**53-1};return n(e)-n(t)||e.intent.label.localeCompare(t.intent.label)}),i=70+t*Pe;for(let e of r){s[e.intent.id]={x:n.intentX,y:i};let t=i;for(let r of e.children){let e=p(r);te(r,n.assetX,t),t+=e.height+je}i+=e.height+Ne}});let ne=70;for(let e of a){if(ee.has(e.id))continue;let t=p(e);te(e,g,ne),ne+=t.height+je}if(r){let e=i.map(e=>s[e.id]?.y).filter(e=>typeof e==`number`),t=e.length?Math.min(...e):70,n=e.length?Math.max(...e):70;s[r.id]={x:40,y:Math.round((t+n)/2)}}let re=Math.min(...Object.values(s).map(e=>e.y),...c.map(e=>e.y),40);if(re<40){let e=40-re;Object.values(s).forEach(t=>{t.y+=e}),c.forEach(t=>{t.y+=e})}return Object.entries(n).forEach(([e,t])=>{s[e]&&(s[e]={x:t.x,y:t.y})}),{positions:s,groups:c}}function Re(e,t,n,r){let i=e.x+we(n),a=e.y+T(n)/2,o=t.x,s=t.y+T(r)/2,c=o-i,l=c>=0?1:-1,u=Math.max(70,Math.abs(c)/2);return`M ${i} ${a} C ${i+u*l} ${a}, ${o-u*l} ${s}, ${o} ${s}`}function ze(e,t,n,r){e.querySelectorAll(`path.topology-edge`).forEach((e,i)=>{let a=n[i];if(!a)return;let o=t[a.from],s=t[a.to],c=r.get(a.from),l=r.get(a.to);o&&s&&c&&l&&e.setAttribute(`d`,Re(o,s,c,l))})}function Be(e){let{canvas:t,topology:n,zoom:r,savedPositions:i,selectedNodeId:a,filters:o,showInfrastructure:s,onSelectNode:c,onDragNode:l}=e;if(!n?.nodes?.length){t.innerHTML=`<p class="empty-state" style="padding:24px">Select a partition to visualize its topology.</p>`;return}let u=n.nodes,d=n.edges??[];if(!s){let e=new Set(u.filter(e=>e.kind!==`asset`||e.meta?.tier!==`infrastructure`).map(e=>e.id));u=u.filter(t=>e.has(t.id)),d=d.filter(t=>e.has(t.from)&&e.has(t.to))}d=d.filter(e=>o[e.kind]!==!1);let f=new Map(u.map(e=>[e.id,e])),{positions:p,groups:m}=Le(u,d,i),h=f.get(a)??u.find(e=>e.kind===`intent`)??u[0],g=400,_=260;u.forEach(e=>{let t=p[e.id];t&&(g=Math.max(g,t.x+we(e)),_=Math.max(_,t.y+T(e)))}),m.forEach(e=>{g=Math.max(g,e.x+e.width),_=Math.max(_,e.y+e.height)});let ee=g+60,te=_+60,ne=[`<div class="topology-svg-frame">`,`<svg class="topology-svg" viewBox="0 0 ${ee} ${te}" width="${Math.round(ee*r)}" height="${Math.round(te*r)}" xmlns="http://www.w3.org/2000/svg">`,`<defs><filter id="ts"><feDropShadow dx="0" dy="6" stdDeviation="10" flood-color="rgba(0,0,0,0.28)"/></filter></defs>`];m.slice().sort((e,t)=>t.width*t.height-e.width*e.height).forEach(e=>{ne.push(`
        <g class="topology-group">
          <rect class="topology-group-box" x="${e.x}" y="${e.y}" width="${e.width}" height="${e.height}" rx="16" />
          <text class="topology-group-label" x="${e.x+12}" y="${e.y+18}">${y(e.label)}</text>
        </g>
      `)});let re=[];d.forEach(e=>{let t=p[e.from],n=p[e.to],r=f.get(e.from),i=f.get(e.to);if(!(!t||!n||!r||!i)&&(re.push(e),ne.push(`<path class="topology-edge ${b(e.kind)}" d="${Re(t,n,r,i)}" />`),e.label)){let a=t.x+we(r),o=t.y+T(r)/2,s=n.x,c=n.y+T(i)/2;ne.push(`<text class="topology-edge-label" x="${(a+s)/2}" y="${(o+c)/2-10}">${y(e.label)}</text>`)}}),u.forEach(e=>{let t=p[e.id];if(!t)return;let n=De(e),r=h?.id===e.id,i=we(e),a=T(e);ne.push(`
      <g class="topology-node ${b(e.kind)}${r?` selected`:``}" data-node="${b(e.id)}" transform="translate(${t.x},${t.y})">
        <rect class="topology-node-card" width="${i}" height="${a}" rx="12" filter="url(#ts)" />
        <rect class="topology-node-accent" width="4" height="${a}" rx="4" fill="${n}" />
        <circle cx="18" cy="18" r="5.5" fill="${Ae(e)}" />
        <text x="32" y="20" class="topology-node-title">${y(`${Oe(e)} ${e.label}`)}</text>
        <text x="32" y="38" class="topology-node-subtitle">${y(ke(e))}</text>
        <text x="14" y="60" class="topology-node-description">${y(be(e.description??``,68))}</text>
      </g>
    `)}),ne.push(`</svg>`,`</div>`),t.innerHTML=ne.join(``);let ie=t.querySelector(`svg.topology-svg`);ie.querySelectorAll(`[data-node]`).forEach(e=>{let t=e.dataset.node;function n(e,t){let n=ie.createSVGPoint();n.x=e,n.y=t;let r=ie.getScreenCTM();if(!r)return{x:e,y:t};let i=n.matrixTransform(r.inverse());return{x:i.x,y:i.y}}let r=!1,i=!1,a=0,o=0,s=0,u=0;e.addEventListener(`pointerdown`,n=>{if(n.button!==0)return;r=!0,i=!1,a=n.clientX,o=n.clientY;let c=p[t];s=c?c.x:0,u=c?c.y:0,e.setPointerCapture(n.pointerId),n.stopPropagation()}),e.addEventListener(`pointermove`,c=>{if(!r)return;let d=n(a,o),m=n(c.clientX,c.clientY),h=s+(m.x-d.x),g=u+(m.y-d.y);!i&&Math.abs(h-s)<3&&Math.abs(g-u)<3||(i=!0,p[t]={x:h,y:g},e.setAttribute(`transform`,`translate(${h},${g})`),e.classList.add(`dragging`),ze(ie,p,re,f),l(t,{...p}),c.stopPropagation())}),e.addEventListener(`pointerup`,n=>{r&&(r=!1,e.releasePointerCapture(n.pointerId),e.classList.remove(`dragging`),i&&l(t,{...p}),n.stopPropagation())}),e.addEventListener(`click`,e=>{if(i){e.stopPropagation(),e.preventDefault();return}c(t,{...p})})})}function Ve(e){e&&(e.innerHTML=`
    <div class="topology-legend-group">
      <div class="topology-legend-heading">Nodes</div>
      ${[{label:`Partition`,color:w.partition},{label:`Intent`,color:w.intent},{label:`Compute`,color:w.runtime},{label:`Config`,color:w.config},{label:`Storage`,color:w.storage},{label:`Network`,color:w.traffic}].map(e=>`
        <div class="topology-legend-item">
          <span class="topology-legend-swatch" style="--legend-color:${e.color}"></span>
          <span>${y(e.label)}</span>
        </div>
      `).join(``)}
    </div>
    <div class="topology-legend-group">
      <div class="topology-legend-heading">Edges</div>
      ${[{cls:`contains`,label:`Containment`},{cls:`join`,label:`Intent join`},{cls:`routesTo`,label:`Route`},{cls:`triggers`,label:`Trigger`},{cls:`uses`,label:`Uses`},{cls:`logsTo`,label:`Logs`},{cls:`network`,label:`Network`},{cls:`dependsOn`,label:`Asset dep.`},{cls:`outputRef`,label:`Output ref`}].map(e=>`
        <div class="topology-legend-item">
          <span class="topology-edge-swatch ${b(e.cls)}"></span>
          <span>${y(e.label)}</span>
        </div>
      `).join(``)}
    </div>
  `)}var He=3e3,Ue=200,We=()=>void 0,Ge=[],Ke=[],qe=``,E=null,Je=null,Ye={},Xe={},Ze,Qe=!1,$e=!1,et=``;function tt(e){We=e,document.getElementById(`scanStartButton`)?.addEventListener(`click`,()=>ft().catch(We)),document.getElementById(`scanGenerateButton`)?.addEventListener(`click`,()=>Tt().catch(We)),document.getElementById(`scanList`)?.addEventListener(`click`,e=>{let t=e.target.closest(`[data-scan-select]`);t&&pt(t.dataset.scanSelect??``).catch(We)}),document.getElementById(`scanBundleResult`)?.addEventListener(`change`,e=>{let t=e.target;if(!(t instanceof HTMLInputElement))return;let n=t.dataset.intentToggle;n&&(Ye[n]=t.checked,Et())}),document.getElementById(`scanBundleResult`)?.addEventListener(`click`,e=>{let t=e.target.closest(`[data-scan-save]`);t&&Ot(t.dataset.scanSave===`reconcile`).catch(We)}),document.getElementById(`scanStackSelect`)?.addEventListener(`change`,e=>{let t=e.target;if(!(t instanceof HTMLInputElement))return;let n=t.dataset.scanStack;n&&(Xe[n]=t.checked,_t())}),document.getElementById(`scanStackAll`)?.addEventListener(`click`,()=>vt(!0)),document.getElementById(`scanStackNone`)?.addEventListener(`click`,()=>vt(!1))}function nt(e={}){if(rt(e),Qe=!document.getElementById(`scanPanel`)?.classList.contains(`hidden`),!Qe){it();return}Ge.length===0&&Ke.length===0?ct().catch(We):dt(),at()}function rt(e){let t=document.getElementById(`scanPartitionName`);if(!t)return;let n=t.value.trim(),r=!n||n===et;if(e.resetTarget){r&&(t.value=``,et=``);return}let i=e.targetPartition?.trim()??``;i&&r&&(t.value=i,et=i)}function it(){Ze!==void 0&&(window.clearTimeout(Ze),Ze=void 0)}function at(){if(Ze!==void 0)return;let e=async()=>{if(Ze=void 0,Qe){try{await ct(),qe&&st()&&await mt()}catch{}Qe&&ot()&&(Ze=window.setTimeout(e,He))}};ot()&&(Ze=window.setTimeout(e,He))}function ot(){return Ke.some(e=>e.status===`Queued`||e.status===`Running`)}function st(){return!E||E.status===`Queued`||E.status===`Running`}async function ct(){let e=await v(`/api/scans`);Ge=(e.pushers??[]).filter(e=>/aws|gcp/i.test(e)),Ke=e.scans??[],lt(),dt()}function lt(){let e=document.getElementById(`scanPusher`);if(!e)return;let t=e.value;e.innerHTML=Ge.length===0?`<option value="">No scannable pushers configured</option>`:Ge.map(e=>`<option value="${b(e)}">${y(e)}</option>`).join(``),t&&Ge.includes(t)&&(e.value=t)}function ut(e){let t=String(e??``).toLowerCase();return t===`succeeded`?`badge badge-healthy`:t===`failed`?`badge badge-failing`:t===`running`?`badge badge-pending`:`badge badge-neutral`}function dt(){let e=document.getElementById(`scanList`);if(e){if(Ke.length===0){e.className=`empty-state text-sm text-text-muted`,e.textContent=`No scans yet. Start one above.`;return}e.className=`grid gap-1.5`,e.innerHTML=Ke.map(e=>{let t=e.summary??{},n=(e.regions??[]).join(`, `)||`—`,r=e.createdAt?S(e.createdAt):`—`,i=[`${t.bucketCount??0} buckets`,`${t.serviceCount??0} services`,`${t.loadBalancerCount??0} LBs`,`${t.stackCount??0} stacks`,`${t.inventoryCount??0} inventory`].join(` · `);return`
      <div class="flex items-center gap-3 px-3.5 py-2.5 rounded-lg border ${e.scanID===qe?`border-primary/50 bg-primary/[0.06]`:`border-border bg-bg-surface`}">
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-2 flex-wrap">
            <span class="text-[13px] font-semibold text-text-primary truncate">${y(e.pusher)}</span>
            <span class="${ut(e.status)}">${y(e.status??``)}</span>
            <span class="text-[12px] text-text-muted">${y(r)}</span>
          </div>
          <div class="text-[12px] text-text-secondary mt-0.5 truncate">${y(n)} · ${y(i)}</div>
        </div>
        <button class="btn-ghost shrink-0" data-scan-select="${b(e.scanID)}">${e.status===`Succeeded`?`Inspect`:`View`}</button>
      </div>`}).join(``)}}async function ft(){let e=document.getElementById(`scanPusher`)?.value?.trim()??``;if(!e){C(`Select a pusher first.`,`error`);return}let t=document.getElementById(`scanRegions`)?.value?.trim()??``,n=document.getElementById(`scanIncludeTypes`)?.value?.trim()??``,r=document.getElementById(`scanExcludeTypes`)?.value?.trim()??``,i={pusher:e,inventory:document.getElementById(`scanInventory`)?.checked??!1};t&&(i.regions=t.split(`,`).map(e=>e.trim()).filter(Boolean)),n&&(i.includeResourceTypes=n.split(`,`).map(e=>e.trim()).filter(Boolean)),r&&(i.excludeResourceTypes=r.split(`,`).map(e=>e.trim()).filter(Boolean)),qe=(await v(`/api/scans`,{method:`POST`,headers:{"Content-Type":`application/json`},body:JSON.stringify(i)})).scanID??``,E=null,Je=null,C(`Scan queued. The selected pusher will pick it up shortly.`,`success`),await ct(),at()}async function pt(e){e&&(qe=e,Je=null,Ye={},Xe={},await mt(),dt())}async function mt(){qe&&(E=await v(`/api/scans/${encodeURIComponent(qe)}`),ht())}function D(e,t){return`<span class="pill">${y(e)} <strong>${t??0}</strong></span>`}function ht(){let e=document.getElementById(`scanDetailWrap`);if(!e||!E)return;let t=E.status===`Succeeded`||E.status===`Failed`;if(e.classList.toggle(`hidden`,!t),!t){let e=document.getElementById(`scanDetailTitle`);e&&(e.textContent=`Scan ${qe} is ${E.status??`pending`}`);return}let n=document.getElementById(`scanDetailTitle`);n&&(n.textContent=`Scan ${qe}`);let r=document.getElementById(`scanDetailSubtitle`);r&&(r.textContent=[E.account?`account ${E.account}`:``,Array.isArray(E.regions)?E.regions.join(`, `):``].filter(Boolean).join(` · `));let i=E.summary??{},a=document.getElementById(`scanSummary`);a&&(a.innerHTML=[D(`Regions`,i.regionCount),D(`Buckets`,i.bucketCount),D(`EFS`,i.fileSystemCount),D(`Params`,i.parameterCount),D(`Secrets`,i.secretCount),D(`Services`,i.serviceCount),D(`LBs`,i.loadBalancerCount),D(`Stacks`,i.stackCount),D(`Inventory`,i.inventoryCount),D(`Managed`,i.managedCount),D(`Errors`,i.errorCount)].join(``)),yt(),xt(),Ct(),wt(),_t()}function gt(){let e={},t=t=>{for(let n of t??[]){if(n?.managed?.managed)continue;let t=String(n?.stack??``).trim();t&&(e[t]=(e[t]??0)+1)}};return t(E?.buckets),t(E?.fileSystems),t(E?.parameters),t(E?.secrets),t(E?.services),t(E?.loadBalancers),e}function _t(){let e=document.getElementById(`scanStackSelect`);if(!e)return;let t=[...E?.stacks??[]].sort((e,t)=>String(e?.name??``).localeCompare(String(t?.name??``))),n=document.getElementById(`scanStackCount`);if(t.length===0){e.innerHTML=`<div class="text-[12px] text-text-muted px-1">No CloudFormation stacks discovered in this scan.</div>`,n&&(n.textContent=``);return}let r=gt(),i=t.filter(e=>!(e?.managed?.managed??!1)),a=0;e.innerHTML=t.map(e=>{let t=String(e?.name??``),n=e?.managed?.managed??!1,i=!n&&(Xe[t]??!1);i&&a++;let o=r[t]??0;return`
      <label class="flex items-center gap-2.5 px-3 py-1.5 rounded border ${i?`border-primary/50 bg-primary/[0.06]`:`border-border bg-bg-surface`} ${n?`opacity-60`:`cursor-pointer`}">
        <input type="checkbox" ${i?`checked`:``} ${n?`disabled`:``} data-scan-stack="${b(t)}" class="accent-primary" />
        <span class="min-w-0 flex-1 flex items-center gap-2">
          <span class="text-[12px] text-text-primary truncate">${y(t)}</span>
          ${e?.region?`<span class="badge badge-neutral">${y(String(e.region))}</span>`:``}
          <span class="text-[12px] text-text-muted shrink-0">${o} importable</span>
          ${n?`<span class="badge badge-healthy ml-auto">managed</span>`:``}
        </span>
      </label>`}).join(``),n&&(n.textContent=`${a}/${i.length} selected — leave empty to import every stack`)}function vt(e){for(let t of E?.stacks??[]){let n=String(t?.name??``);!n||t?.managed?.managed||(Xe[n]=e)}_t()}function yt(){let e=document.getElementById(`scanManagedList`);if(!e)return;let t=bt(E);if(t.length===0){e.innerHTML=``;return}e.innerHTML=`
    <div class="text-[12px] font-bold uppercase tracking-[0.09em] text-text-muted mb-1.5">Already managed (${t.length})</div>
    <div class="grid gap-1">
      ${t.slice(0,50).map(e=>`
        <div class="flex items-center gap-2 text-[12px] text-text-secondary px-3 py-1.5 rounded border border-border bg-bg-surface">
          <span class="badge badge-neutral">${y(e.kind??``)}</span>
          <span class="text-text-primary truncate">${y(e.identifier??``)}</span>
          <span class="text-text-muted truncate ml-auto">${y(e.partition?`${e.partition}/${e.intent}/${e.asset??``}`:e.existingIntent?`referenced by existing intent`:``)}</span>
        </div>`).join(``)}
      ${t.length>50?`<div class="text-[12px] text-text-muted px-3">+${t.length-50} more</div>`:``}
    </div>`}function bt(e){let t=[],n=(e,n,r)=>{for(let i of n??[])i?.managed?.managed&&t.push({kind:e,identifier:r(i),partition:i.managed.partition,intent:i.managed.intent,asset:i.managed.asset})};return n(`bucket`,e?.buckets,e=>e.name),n(`fileSystem`,e?.fileSystems,e=>e.id),n(`parameter`,e?.parameters,e=>e.name),n(`secret`,e?.secrets,e=>e.name),n(`service`,e?.services,e=>`${e.clusterName??``}/${e.name??``}`),n(`loadBalancer`,e?.loadBalancers,e=>e.name),n(`stack`,e?.stacks,e=>e.name),t}function xt(){let e=document.getElementById(`scanUnmappedList`);if(!e)return;let t=St(E);if(t.length===0){e.innerHTML=``;return}e.innerHTML=`
    <div class="text-[12px] font-bold uppercase tracking-[0.09em] text-text-muted mb-1.5">Foreign CloudFormation stacks (${t.length})</div>
    <div class="grid gap-1">
      ${t.slice(0,25).map(e=>`
        <div class="flex items-center gap-2 text-[12px] text-text-secondary px-3 py-1.5 rounded border border-border bg-bg-surface">
          <span class="badge badge-attention">stack</span>
          <span class="text-text-primary truncate">${y(e.name??``)}</span>
          <span class="text-text-muted truncate ml-auto">${y(e.region??``)} · ${y(e.status??``)}</span>
        </div>`).join(``)}
      ${t.length>25?`<div class="text-[12px] text-text-muted px-3">+${t.length-25} more</div>`:``}
    </div>`}function St(e){return(e?.stacks??[]).filter(e=>!e?.managed?.managed)}function Ct(){let e=document.getElementById(`scanInventoryList`);if(!e)return;let t=E?.inventory??{},n=Object.keys(t).sort();if(n.length===0){e.innerHTML=``;return}e.innerHTML=`
    <div class="text-[12px] font-bold uppercase tracking-[0.09em] text-text-muted mb-1.5">Inventory (not importable)</div>
    <div class="grid gap-1.5">
      ${n.map(e=>{let n=t[e]??{},r=Object.keys(n).sort();return r.length===0?``:`
          <details class="rounded border border-border bg-bg-surface">
            <summary class="px-3 py-2 text-[12px] text-text-primary cursor-pointer select-none">${y(e)} <span class="text-text-muted">(${r.length} types)</span></summary>
            <div class="px-3 pb-2.5 grid gap-1">
              ${r.map(e=>{let t=n[e]??[];if(t.length===0)return``;let r=t.slice(0,Ue);return`
                  <details class="rounded border border-border bg-bg-elevated">
                    <summary class="px-2.5 py-1.5 text-[12px] text-text-secondary cursor-pointer select-none">${y(e)} <span class="text-text-muted">(${t.length})</span></summary>
                    <div class="px-2.5 pb-2 grid gap-0.5">
                      ${r.map(e=>`<div class="text-[12px] text-text-secondary truncate">${y(e.identifier??``)}</div>`).join(``)}
                      ${t.length>r.length?`<div class="text-[12px] text-text-muted">+${t.length-r.length} more</div>`:``}
                    </div>
                  </details>`}).join(``)}
            </div>
          </details>`}).join(``)}
    </div>`}function wt(){let e=document.getElementById(`scanErrorsList`);if(!e)return;let t=E?.errors??[];if(t.length===0){e.innerHTML=``;return}e.innerHTML=`
    <div class="text-[12px] font-bold uppercase tracking-[0.09em] text-text-muted mb-1.5">Scan errors (${t.length})</div>
    <div class="grid gap-1 max-h-52 overflow-y-auto">
      ${t.slice(0,100).map(e=>`
        <div class="text-[12px] text-text-secondary px-3 py-1.5 rounded border border-critical/25 bg-critical/[0.06]">
          ${y([e.region,e.resourceType].filter(Boolean).join(` · `))} — ${y(e.message??``)}
        </div>`).join(``)}
      ${t.length>100?`<div class="text-[12px] text-text-muted px-3">+${t.length-100} more</div>`:``}
    </div>`}async function Tt(){if(!qe){C(`Select a finished scan first.`,`error`);return}let e=document.getElementById(`scanPartitionName`)?.value?.trim()??``;if(!e){C(`Enter a target partition name.`,`error`);return}let t=document.getElementById(`scanGrouping`)?.value??`stack`,n=new URLSearchParams({partition:e,grouping:t}),r=Object.keys(Xe).filter(e=>Xe[e]);r.length>0&&n.set(`stacks`,r.join(`,`));let i=await v(`/api/scans/${encodeURIComponent(qe)}/bundle?${n.toString()}`);Je=i,Ye={};for(let e of i.bundle?.intents??[])Ye[e.manifest?.metadata?.name??``]=!0;Et()}function Et(){let e=document.getElementById(`scanBundleResult`);if(!e)return;if(!Je){e.innerHTML=``;return}let t=Je.draft??{},n=t.warnings??[],r=t.managed??[],i=Je.bundle?.intents??[];if(i.length===0){e.innerHTML=`
      <div class="empty-state text-sm text-text-muted">
        Nothing new to import${r.length>0?` — ${r.length} scanned resources are already managed or imported.`:`.`}
      </div>`;return}let a=i.filter(e=>Ye[e.manifest?.metadata?.name??``]).length;e.innerHTML=`
    ${n.length>0?`
      <div class="grid gap-1 mb-3">
        ${n.map(e=>`<div class="text-[12px] text-warning px-3 py-1.5 rounded border border-warning/25 bg-warning/[0.06]">${y(e)}</div>`).join(``)}
      </div>`:``}
    <div class="grid gap-1.5 mb-3">
      ${i.map(e=>{let t=e.manifest??{},n=t.metadata?.name??``,r=t.spec?.target?.region??``,i=t.spec?.assets??[],a=Ye[n]??!1;return`
          <label class="flex items-start gap-2.5 px-3.5 py-2.5 rounded-lg border ${a?`border-primary/50 bg-primary/[0.06]`:`border-border bg-bg-surface`} cursor-pointer">
            <input type="checkbox" ${a?`checked`:``} data-intent-toggle="${b(n)}" class="accent-primary mt-0.5" />
            <span class="min-w-0 flex-1">
              <span class="flex items-center gap-2 flex-wrap">
                <span class="text-[13px] font-semibold text-text-primary">${y(n)}</span>
                <span class="badge badge-neutral">${y(r)}</span>
              </span>
              <span class="flex gap-1 flex-wrap mt-1">
                ${i.map(e=>`<span class="pill">${y(e.type??``)} · ${y(e.name??``)}</span>`).join(``)}
              </span>
            </span>
          </label>`}).join(``)}
    </div>
    <details class="rounded border border-border bg-bg-surface mb-3">
      <summary class="px-3 py-2 text-[12px] text-text-primary cursor-pointer select-none">Manifest preview (selected: ${a}/${i.length})</summary>
      <pre class="px-3 pb-3 text-[12px] text-text-secondary overflow-x-auto whitespace-pre">${y(Dt(i))}</pre>
    </details>
    <div class="flex gap-2 flex-wrap">
      <button class="btn-primary" data-scan-save="reconcile" ${a===0?`disabled`:``}>Save &amp; reconcile</button>
      <button class="btn-secondary" data-scan-save="save" ${a===0?`disabled`:``}>Save only</button>
    </div>`}function Dt(e){let t=e.filter(e=>Ye[e.manifest?.metadata?.name??``]);return JSON.stringify(t.map(e=>e.manifest),null,2)}async function Ot(e){if(!Je||$e)return;let t=document.getElementById(`scanPartitionName`)?.value?.trim()??``;if(!t){C(`Enter a target partition name.`,`error`);return}let n=(Je.bundle?.intents??[]).filter(e=>Ye[e.manifest?.metadata?.name??``]);if(n.length===0){C(`Select at least one intent.`,`error`);return}$e=!0;try{let r=await kt(t);await v(`/api/partitions/${encodeURIComponent(t)}/bundle`,{method:`PUT`,headers:{"Content-Type":`application/json`},body:JSON.stringify({partition:r?.partition?.manifest??Je.bundle.partition,partitionExpectedVersionID:r?.partition?.manifestVersionID||void 0,intents:n,removeMissingIntents:!1})}),e&&await v(`/api/partitions/${encodeURIComponent(t)}/reconcile`,{method:`POST`}),C(r?`Bundle added to partition ${t}.`:`Bundle saved to partition ${t}.`,`success`),window.location.search=`?partition=${encodeURIComponent(t)}`}finally{$e=!1}}async function kt(e){try{return await v(`/api/partitions/${encodeURIComponent(e)}`)}catch{return null}}var At=()=>void 0,jt=[],Mt=[],Nt=[],Pt=!1,O=!1,Ft=``,k=new Map,It=new Map,Lt=``;function Rt(e){At=e,document.getElementById(`pusherSaveButton`)?.addEventListener(`click`,()=>Qt().catch(At)),document.getElementById(`repoSaveButton`)?.addEventListener(`click`,()=>$t().catch(At)),document.getElementById(`repoSourceType`)?.addEventListener(`change`,Zt),document.getElementById(`repoAssignSave`)?.addEventListener(`click`,()=>nn().catch(At)),document.getElementById(`repoAssignCancel`)?.addEventListener(`click`,tn),zt(`repoPartitionPicker`,k),zt(`repoAssignPicker`,It),document.getElementById(`pusherList`)?.addEventListener(`click`,e=>{let t=e.target.closest(`[data-pusher-delete]`);t&&rn(t.dataset.pusherDelete??``).catch(At)}),document.getElementById(`repoList`)?.addEventListener(`click`,e=>{let t=e.target.closest(`[data-repo-action]`);if(!t)return;let n=t.dataset.repoName??``;t.dataset.repoAction===`delete`&&an(n).catch(At),t.dataset.repoAction===`ingest`&&on(n).catch(At),t.dataset.repoAction===`assign`&&en(n)})}function zt(e,t){let n=document.getElementById(e);n&&(n.addEventListener(`change`,n=>{let r=n.target;if(!(r instanceof HTMLInputElement))return;let i=r.dataset.bindingCheck;i&&(r.checked?t.set(i,t.get(i)??{selector:``,path:``}):t.delete(i),Wt(e,t))}),n.addEventListener(`input`,e=>{let n=e.target;if(!(n instanceof HTMLInputElement))return;let r=n.dataset.bindingSelector??n.dataset.bindingPath;if(!r)return;let i=t.get(r)??{selector:``,path:``};n.dataset.bindingSelector&&(i.selector=n.value),n.dataset.bindingPath&&(i.path=n.value),t.set(r,i)}))}function Bt(e={}){Vt(e);let t=document.getElementById(`registryPanel`);!t||t.classList.contains(`hidden`)||(Pt?(qt(),Jt(),Yt(),Xt(),Wt(`repoPartitionPicker`,k),Wt(`repoAssignPicker`,It),Zt()):Gt().catch(e=>{Kt(e),At(e)}))}function Vt(e){let t=e.targetPartition?.trim()??``,n=k.size===0||k.size===1&&Ft!==``&&k.has(Ft);if(e.resetTarget){n&&(k.clear(),Ft=``);return}t&&n&&(k.clear(),k.set(t,{selector:``,path:``}),Ft=t)}function Ht(e){return e.bindings&&e.bindings.length?e.bindings:e.partition?[{partition:e.partition,path:e.path}]:[]}function Ut(e){return[...e.entries()].map(([e,t])=>{let n={partition:e};return t.selector.trim()&&(n.selector=t.selector.trim()),t.path.trim()&&(n.path=t.path.trim()),n})}function Wt(e,t){let n=document.getElementById(e);if(!n)return;let r=[...new Set([...Nt,...t.keys()])].sort((e,t)=>e.localeCompare(t));if(r.length===0){n.innerHTML=`<p class="text-[12px] text-text-muted">No partitions found. Create one first from Applications or Build.</p>`;return}n.innerHTML=r.map(e=>{let n=t.has(e),r=t.get(e)??{selector:``,path:``};return`
      <div class="px-2.5 py-1.5 rounded border ${n?`border-primary/50 bg-primary/[0.06]`:`border-border bg-bg-surface`}">
        <label class="flex items-center gap-2 cursor-pointer">
          <input type="checkbox" data-binding-check="${b(e)}" ${n?`checked`:``} class="accent-primary" />
          <span class="text-[12px] text-text-primary truncate flex-1">${y(e)}</span>
          ${n?``:`<span class="text-[12px] text-text-muted">not assigned</span>`}
        </label>
        ${n?`
        <div class="grid grid-cols-2 gap-2 mt-2 pl-6">
          <input class="search-input" data-binding-selector="${b(e)}" value="${b(r.selector)}" placeholder="Stack selector (empty = all)" />
          <input class="search-input" data-binding-path="${b(e)}" value="${b(r.path)}" placeholder="/partitions/${b(e)}/payloads/aws" />
        </div>`:``}
      </div>`}).join(``)}async function Gt(){let[e,t,n]=await Promise.all([v(`/api/pushers`),v(`/api/repos`),v(`/api/overview`).catch(()=>null)]);jt=e.pushers??[],Mt=t.repos??[],Nt=(n?.partitions??[]).map(e=>String(e?.name??``)).filter(Boolean),Pt=!0,qt(),Jt(),Yt(),Xt(),Wt(`repoPartitionPicker`,k),Wt(`repoAssignPicker`,It),Zt()}function Kt(e){let t=`Could not load registry data: ${e instanceof Error?e.message:`request failed`}`;for(let e of[`pusherList`,`repoList`]){let n=document.getElementById(e);n&&(n.innerHTML=`<p class="text-[13px] text-critical">${y(t)}</p>`)}}function qt(){let e=document.getElementById(`pusherList`);if(e){if(jt.length===0){e.innerHTML=`<p class="text-[13px] text-text-muted">No pushers registered yet.</p>`;return}e.innerHTML=jt.map(e=>`
      <div class="flex items-center justify-between gap-3 border border-border rounded px-3 py-2">
        <div class="min-w-0">
          <div class="text-sm text-text-primary font-semibold">${y(e.name)}</div>
          <div class="text-[12px] text-text-secondary truncate">${y(e.observedApiUrl||`Observed API URL not configured`)}${e.account?` · account ${y(e.account)}`:``}${e.region?` · ${y(e.region)}`:``}</div>
        </div>
        <button class="btn-ghost text-[12px]" data-pusher-delete="${b(e.name)}">Remove</button>
      </div>`).join(``)}}function Jt(){let e=document.getElementById(`repoList`);if(e){if(Mt.length===0){e.innerHTML=`<p class="text-[13px] text-text-muted">No repositories registered yet.</p>`;return}e.innerHTML=Mt.map(e=>{let t=Ht(e),n=t.length?t.map(e=>`<span class="pill">${y(e.partition)}${e.selector?` <span class="text-text-muted">· ${y(e.selector)}</span>`:``}</span>`).join(` `):`<span class="pill">no partitions</span>`,r=e.sourceType===`monofs`?`MonoFS`:e.sourceType===`native`?`Native`:`Git`,i=e.sourceType===`native`,a=e.lastSyncError?`<div class="text-[12px] text-critical truncate">${y(e.lastSyncError)}</div>`:e.lastSyncedAt?`<div class="text-[12px] text-text-muted">last ingest ${y(S(e.lastSyncedAt))}</div>`:``;return`
      <div class="border border-border rounded px-3 py-2">
        <div class="flex items-center justify-between gap-3">
          <div class="min-w-0">
            <div class="text-sm text-text-primary font-semibold">${y(e.name)}</div>
            <div class="flex flex-wrap gap-1 mt-1">${n}</div>
            <div class="text-[12px] text-text-secondary truncate mt-1">${r}${i?` · no repository required`:` · pusher ${y(e.pusher||`unassigned`)} · ${y(e.source||e.path||`no source`)}`}</div>
            ${a}
          </div>
          <div class="flex items-center gap-2 shrink-0">
            <button class="btn-secondary text-[12px] px-2 py-0.5" data-repo-action="assign" data-repo-name="${b(e.name)}">Assign</button>
            ${i?``:`<button class="btn-secondary text-[12px] px-2 py-0.5" data-repo-action="ingest" data-repo-name="${b(e.name)}"${e.pusher?``:` disabled title="Assign a pusher first"`}>Ingest</button>`}
            ${i?``:`<button class="btn-ghost text-[12px]" data-repo-action="delete" data-repo-name="${b(e.name)}">Remove</button>`}
          </div>
        </div>
      </div>`}).join(``)}}function Yt(){let e=document.getElementById(`repoPusher`);if(!e)return;let t=e.value;e.innerHTML=`<option value="">— none (bind later) —</option>`+jt.map(e=>`<option value="${b(e.name)}">${y(e.name)}</option>`).join(``),t&&(e.value=t)}function Xt(e){let t=document.getElementById(`repoAssignPusher`);if(!t)return;let n=e??t.value;t.innerHTML=`<option value="">— none (bind later) —</option>`+jt.map(e=>`<option value="${b(e.name)}">${y(e.name)}</option>`).join(``),n&&jt.some(e=>e.name===n)&&(t.value=n)}function Zt(){let e=document.getElementById(`repoSourceType`)?.value??`git`,t=document.getElementById(`repoSourceLabel`),n=document.getElementById(`repoSource`),r=document.getElementById(`repoBranchField`);t&&(t.textContent=e===`monofs`?`MonoFS repository path`:`Git URL or local checkout`),n&&(n.placeholder=e===`monofs`?`/.repos/github.com/org/strata`:`https://github.com/org/strata.git`),r&&(r.hidden=e===`monofs`)}async function Qt(){if(O)return;let e=e=>document.getElementById(e)?.value?.trim()??``,t={name:e(`pusherName`),account:e(`pusherAccount`),region:e(`pusherRegion`),observedApiUrl:e(`pusherUrl`),tokenEnv:e(`pusherTokenEnv`),token:e(`pusherToken`),description:e(`pusherDescription`)};if(!t.observedApiUrl){C(`Pusher URL is required`,`error`);return}O=!0;try{await v(`/api/pushers`,{method:`POST`,headers:{"Content-Type":`application/json`},body:JSON.stringify(t)}),C(`Pusher ${t.name||t.account} registered`,`success`),[`pusherName`,`pusherUrl`,`pusherToken`,`pusherDescription`].forEach(e=>{let t=document.getElementById(e);t&&(t.value=``)}),await Gt()}finally{O=!1}}async function $t(){if(O)return;let e=e=>document.getElementById(e)?.value?.trim()??``,t=e(`repoName`),n=document.getElementById(`repoSourceType`)?.value??`git`,r=document.getElementById(`repoPusher`)?.value??``,i=Ut(k),a=e(`repoSource`);if(!t){C(`Repository name is required`,`error`);return}if(!a){C(`Repository source is required`,`error`);return}if(n===`monofs`&&!a.startsWith(`/`)&&!a.startsWith(`monofs://`)){C(`MonoFS sources must start with / or monofs://`,`error`);return}let o={name:t,sourceType:n,pusher:r,bindings:i,source:a,branch:n===`git`?e(`repoBranch`):``,assemblySubdir:e(`repoAssemblySubdir`)||`cdk.out`,description:e(`repoDescription`)};O=!0;try{await v(`/api/repos`,{method:`POST`,headers:{"Content-Type":`application/json`},body:JSON.stringify(o)}),C(`Repo ${t} registered`,`success`),[`repoName`,`repoSource`,`repoBranch`,`repoPath`,`repoDescription`].forEach(e=>{let t=document.getElementById(e);t&&(t.value=``)}),k.clear(),Ft=``,await Gt()}finally{O=!1}}function en(e){let t=Mt.find(t=>t.name===e);if(!t)return;Lt=e,It.clear(),Xt(t.pusher??``);for(let e of Ht(t))It.set(e.partition,{selector:e.selector??``,path:e.path??``});document.getElementById(`repoAssignPanel`)?.classList.remove(`hidden`);let n=document.getElementById(`repoAssignName`);n&&(n.textContent=e),Wt(`repoAssignPicker`,It)}function tn(){Lt=``,It.clear(),document.getElementById(`repoAssignPanel`)?.classList.add(`hidden`)}async function nn(){if(O||!Lt)return;let e=Ut(It),t=document.getElementById(`repoAssignPusher`)?.value??``;O=!0;try{await v(`/api/repos/${encodeURIComponent(Lt)}/bindings`,{method:`PUT`,headers:{"Content-Type":`application/json`},body:JSON.stringify({bindings:e,pusher:t})}),C(`Assignments updated for ${Lt}`,`success`),tn(),await Gt()}finally{O=!1}}async function rn(e){e&&(await v(`/api/pushers/${encodeURIComponent(e)}`,{method:`DELETE`}),C(`Pusher ${e} removed`,`success`),await Gt())}async function an(e){e&&(await v(`/api/repos/${encodeURIComponent(e)}`,{method:`DELETE`}),Lt===e&&tn(),C(`Repo ${e} removed`,`success`),await Gt())}async function on(e){if(!(!e||O)){O=!0;try{C(`Ingested ${e}: ${((await v(`/api/repos/${encodeURIComponent(e)}/ingest`,{method:`POST`})).intents??[]).length} intent(s)`,`success`),await Gt()}finally{O=!1}}}var sn=e=>console.error(e),cn=[],ln=!1;function un(e){sn=e,document.getElementById(`unmanagedRefreshButton`)?.addEventListener(`click`,()=>fn().catch(sn)),document.getElementById(`unmanagedList`)?.addEventListener(`click`,e=>{let t=e.target.closest(`[data-unmanaged-associate]`);t&&mn(t.dataset.unmanagedAssociate??``).catch(sn)})}function dn(e={}){fn().catch(sn)}async function fn(){if(ln)return;ln=!0;let e=document.getElementById(`unmanagedList`);e&&(e.innerHTML=`<div class="loading-state text-sm text-text-muted">Loading stacks…</div>`);try{let e=await v(`/api/aws/unmanaged`);cn=Array.isArray(e?.stacks)?e.stacks:[],pn(Array.isArray(e?.warnings)?e.warnings:[])}finally{ln=!1}}function pn(e){let t=document.getElementById(`unmanagedList`);if(!t)return;let n=e.length?`<div class="text-[12px] text-amber-300 mb-2">${e.map(y).join(`<br>`)}</div>`:``;if(!cn.length){t.innerHTML=n+`<div class="text-[12px] text-text-muted">No unmanaged stacks detected. Every live stack is covered by a repository-backed partition.</div>`;return}t.innerHTML=n+`<table class="data-table w-full text-left">
    <thead><tr>
      <th>State</th><th>Stack</th><th>Region</th><th>Pusher</th><th>Status</th><th>Drift</th><th>Partition</th><th></th>
    </tr></thead>
    <tbody>${cn.map(e=>{let t=e.state===`missing-repo`?`<span class="badge badge-attention">missing repo</span>`:`<span class="badge">unmanaged</span>`,n=e.partition?y(e.partition):`—`,r=e.driftStatus?y(e.driftStatus):`—`;return`<tr>
      <td>${t}</td>
      <td class="font-mono text-[12px]">${y(e.stackName??``)}</td>
      <td class="text-[12px]">${y(e.region??``)}</td>
      <td class="text-[12px]">${y(e.pusher??``)}</td>
      <td class="text-[12px]">${y(e.stackStatus??``)}</td>
      <td class="text-[12px]">${r}</td>
      <td class="text-[12px]">${n}</td>
      <td><button class="btn-secondary" data-unmanaged-associate="${y(e.stackName??``)}">Associate repo</button></td>
    </tr>`}).join(``)}</tbody>
  </table>`}async function mn(e){let t=cn.find(t=>t.stackName===e);if(!t)return;let n=window.prompt(`Repository URL to associate with ${e}:`);if(!n)return;let r={repoUrl:n,pusher:t.pusher??``,account:t.account??``,region:t.region??``};t.partition&&(r.partition=t.partition);let i=await v(`/api/aws/unmanaged/${encodeURIComponent(e)}/associate`,{method:`POST`,headers:{"Content-Type":`application/json`},body:JSON.stringify(r)});if(i?.publishError){C(`Repo registered, but the MonoFS publish failed: ${i.publishError}`,`error`),await fn();return}let a=i?.publish;if(a?.repository?.pullRequestUrl)C(`MR/PR ${a.repository.pullRequestCreated?`created`:`ready to open`}: ${a.repository.pullRequestUrl} (${a.repository.targetBranch??i?.branch??``})`,`success`);else if(a?.repository?.targetBranch)C(`Published review branch ${a.repository.targetBranch}`,`success`);else{let e=Object.keys(i?.files??{}).length;C(`Prepared ${i?.branch??`adoption branch`} (${e} file(s)). Publish the branch through MonoFS to open the MR.`,`success`)}await fn()}var hn=()=>void 0,gn=null,_n=!1;function vn(e){hn=e,document.getElementById(`trafficRefresh`)?.addEventListener(`click`,()=>{bn(!0).catch(hn)}),document.getElementById(`trafficProviderFilter`)?.addEventListener(`change`,()=>{bn(!0).catch(hn)}),document.getElementById(`trafficSourceFilter`)?.addEventListener(`change`,()=>{bn(!0).catch(hn)}),document.getElementById(`trafficSearch`)?.addEventListener(`input`,()=>xn()),document.getElementById(`trafficTable`)?.addEventListener(`click`,e=>{let t=e.target.closest(`[data-traffic-action]`);if(!t)return;let n=Number.parseInt(t.dataset.trafficPort??``,10);Sn(t.dataset.trafficAction??``,n).catch(hn)})}async function yn(e=!1){let t=document.getElementById(`trafficPanel`);if(!(!t||t.classList.contains(`hidden`))){if(!gn||e){await bn(!1);return}xn()}}async function bn(e){if(_n)return;_n=!0,(e||!gn)&&wn(`<div class="s-empty">Loading load balancers…</div>`);let t=new URLSearchParams,n=Tn(`trafficProviderFilter`),r=Tn(`trafficSourceFilter`);n&&t.set(`provider`,n),r&&t.set(`source`,r);try{gn=await v(`/api/traffic/loadbalancers${t.toString()?`?${t}`:``}`),xn()}catch(e){wn(`<div class="s-empty">Failed to load load balancers: ${y(String(e))}</div>`),hn(e)}finally{_n=!1}}function xn(){if(!gn)return;let e=En(`trafficSearch`).toLowerCase(),t=gn.records.filter(t=>e?[t.name,t.provider,t.scope,t.location,t.endpoint,t.partition,t.intent,t.asset].filter(Boolean).join(` `).toLowerCase().includes(e):!0),n=document.getElementById(`trafficSummary`);if(n){let e=(gn.sources??[]).filter(e=>e.count>0).map(e=>`${e.source} ${e.count}`).join(` · `);n.textContent=`${t.length} of ${gn.records.length} load balancers${e?` · ${e}`:``}`}let r=[...gn.errors??[]].filter(Boolean),i=r.length?`<div class="rounded border border-warning/40 bg-warning/[0.06] px-3 py-2 mb-3 text-[12px] text-warning">${r.map(y).join(`<br>`)}</div>`:``;if(!t.length){wn(`${i}<div class="s-empty">No load balancers matched.</div>`);return}wn(`${i}<div class="s-table-wrap"><table class="s-table">
    <thead><tr>
      <th>Provider</th><th>Name</th><th>Kind</th><th>Status</th><th>Source</th><th>Endpoint</th><th>Listeners</th><th>Backends</th><th>Owner</th><th>Updated</th><th>Actions</th>
    </tr></thead>
    <tbody>${t.map(e=>{let t=e.endpoint?`<span class="font-mono text-[12px]" title="${y(e.endpoint)}">${y(be(e.endpoint,64))}</span>`:`<span class="text-text-muted">—</span>`,n=(e.listeners??[]).length?e.listeners.map(e=>{let t=e.protocol||`tcp`,n=e.port?`:${e.port}`:``;return`${y(t)}${n}${e.tls?` tls`:``}`}).join(`, `):`<span class="text-text-muted">—</span>`,r=(e.backends??[]).length?`<span title="${y(e.backends.map(e=>e.target).join(`, `))}">${e.backends.length} target${e.backends.length===1?``:`s`}</span>`:`<span class="text-text-muted">—</span>`,i=e.partition?`<span class="font-mono text-[12px]">${y(e.partition)}${e.intent?` / ${y(e.intent)}`:``}${e.asset?` / ${y(e.asset)}`:``}</span>`:`<span class="text-text-muted">lb-edge</span>`,a=e.detail?`<div class="text-[12px] text-text-muted mt-0.5">${y(be(e.detail,110))}</div>`:``,o=e.links?.guardian?`<a href="${y(e.links.guardian)}" class="text-text-primary no-underline hover:underline">${y(e.name)}</a>`:y(e.name),s=e.updatedAt?S(e.updatedAt):`—`,c=e.listeners?.[0]?.port??0,l=e.status.toLowerCase()===`drained`||(e.detail??``).toLowerCase().includes(`operator-drained`),u=e.provider===`lb-edge`&&c>0?`<button class="btn-ghost text-[12px] px-2 py-0.5" type="button" data-traffic-action="${l?`restore`:`drain`}" data-traffic-port="${c}">${l?`Restore`:`Drain`}</button>`:`<span class="text-text-muted">—</span>`;return`<tr>
      <td><span class="s-badge">${y(e.provider)}</span></td>
      <td><strong>${o}</strong>${a}</td>
      <td class="text-[12px]">${y(x(e.kind))}</td>
      <td><span class="s-status ${Cn(e.status)}">${y(e.status||`Unknown`)}</span></td>
      <td class="text-[12px]">${y(x(e.source))}</td>
      <td>${t}</td>
      <td class="text-[12px]">${n}</td>
      <td class="text-[12px]">${r}</td>
      <td>${i}</td>
      <td class="text-[12px] whitespace-nowrap">${s}</td>
      <td>${u}</td>
    </tr>`}).join(``)}</tbody>
  </table></div>`)}async function Sn(e,t){if(!Number.isFinite(t)||t<=0)return;let n=``;if(e===`drain`){let e=window.prompt(`Reason for draining port ${t} (optional):`,`maintenance`);if(e===null)return;n=e}C(`lb-edge ${e} on port ${t}: ${(await v(`/api/traffic/actions`,{method:`POST`,headers:{"Content-Type":`application/json`},body:JSON.stringify({provider:`lb-edge`,action:e,port:t,reason:n})}))?.result?.status??`ok`}`,`success`),await bn(!0)}function Cn(e){switch(e.toLowerCase()){case`healthy`:case`insync`:case`in sync`:return`s-status-healthy`;case`drifted`:case`failing`:return`s-status-critical`;case`degraded`:case`progressing`:return`s-status-warning`;case`pending`:case`registered`:return`s-status-pending`;default:return`s-status-unknown`}}function wn(e){let t=document.getElementById(`trafficTable`);t&&(t.innerHTML=e)}function Tn(e){return document.getElementById(e)?.value.trim()??``}function En(e){return document.getElementById(e)?.value.trim()??``}var Dn=262,On=320,kn=64,An=3,jn=28,Mn=46,Nn=18,Pn=26,Fn=12,In=/^[a-z][a-z0-9-]*$/,Ln=`guardian.builder.v1.`,Rn=`guardian.builder.templates.v1`,A={aws:[`CDKStack`,`Secret`,`Volume`,`Config`,`Compute`,`LoadBalancer`,`Database`,`SQLDatabase`,`ObjectStore`,`Network`,`Observability`],gcp:[`Secret`,`Volume`,`Config`,`Compute`,`LoadBalancer`,`Database`,`SQLDatabase`,`ObjectStore`,`Network`,`Observability`],kubernetes:[`Volume`,`Config`,`Secret`,`Compute`,`ImageBuild`,`TraefikRoute`,`LoadBalancer`,`ObjectStore`,`Database`,`SQLDatabase`,`Observability`,`K8sResource`,`Network`],docker:[`Volume`,`Config`,`Network`,`Secret`,`Compute`,`ImageBuild`,`TraefikRoute`,`LoadBalancer`,`ObjectStore`,`Database`,`SQLDatabase`,`Observability`],local:[`Compute`,`Database`,`SQLDatabase`],other:[`Compute`,`Database`,`SQLDatabase`,`Volume`,`Config`,`Network`,`Secret`,`LoadBalancer`,`TraefikRoute`,`ObjectStore`,`Observability`,`ImageBuild`,`CDKStack`,`K8sResource`]},j={aws:`AWS`,gcp:`GCP`,kubernetes:`Kubernetes`,docker:`Docker`,local:`Local`,other:`Pusher`},zn={Compute:`Set an image, then connect a Network, Volume, or Config.`,LoadBalancer:`Connect the services it should route to.`,TraefikRoute:`Connect the compute service to expose.`,Database:`Connect a volume and a network.`,SQLDatabase:`Connect a volume and a network.`,ObjectStore:`Connect a volume or set an endpoint.`,Observability:`Connect target compute assets; the pusher injects or deploys the OTEL collector.`,Volume:`Set a size, then connect a service.`,Config:`Add inline content or data files.`,Network:`Connect services that share this network.`,Secret:`Set a secret reference or inline value.`,ImageBuild:`Set the repository and source image.`,CDKStack:`Set the AWS payload path.`,K8sResource:`Set the manifest payload path.`},Bn={Compute:[`image`,`replicas`,`ports`,`env`,`networks`],ImageBuild:[`repository`,`sourceImage`,`buildContext`,`dockerfile`],CDKStack:[`context`,`env`],Database:[`engine`,`version`,`database`,`user`,`port`,`volume`,`networks`],SQLDatabase:[`engine`,`version`,`database`,`user`,`port`,`volume`,`networks`],Volume:[`size`,`accessMode`,`class`],Config:[`format`,`content`,`data`],Network:[`driver`,`scope`,`internal`],Secret:[`secretRef`,`value`],LoadBalancer:[`targets`,`listeners`,`serviceType`,`config`,`networks`],TraefikRoute:[`hostname`,`target`,`portName`],ObjectStore:[`engine`,`endpoint`,`buckets`,`versioning`,`volume`,`config`,`networks`],Observability:[`provider`,`targets`,`endpoint`,`receivers`,`exporters`,`config`,`volume`,`networks`],K8sResource:[`namespace`]},M,N=null,Vn=[],Hn=new Map,Un=[],Wn=!1,Gn=!1,Kn=new Map,qn=[],Jn,Yn,Xn,Zn=[],Qn=[],$n=!1,er=null,tr=null,nr=new Map,rr=null,ir=``,P=[],ar=!1;function or(e){return M=e,ar||(ar=!0,window.addEventListener(`beforeunload`,e=>{N?.dirty&&(e.preventDefault(),e.returnValue=``)}),Sa(),Ui(),sr().catch(e.onError)),{render:()=>F(),open:e=>cr(e)}}async function sr(){if(!(Wn||Gn)){Gn=!0;try{let[e,t]=await Promise.all([v(`/api/catalog`),v(`/api/pushers`).catch(()=>({pushers:[]}))]);Vn=e?.assetTypes??[],Hn=new Map(Vn.map(e=>[e.type,e]));let n=(e?.pushers??[]).map(e=>({name:e,kind:z(e)})),r=(t?.pushers??[]).map(e=>({name:e.name,kind:e.provider?String(e.provider).toLowerCase():z(e.name),account:e.account,region:e.region,description:e.description})),i=new Map;for(let e of[...n,...r])i.set(e.name,{...i.get(e.name),...e});Un=[...i.values()].sort((e,t)=>e.name.localeCompare(t.name))}finally{Wn=!0,Gn=!1}}}function cr(e){if(!e){if(N&&N.isNew){F();return}if(N?.dirty){ha(`Discard unsaved changes?`,`You have unsaved changes for "${N.editingPartition}". Starting a new partition will discard them.`,`Discard and start new`,!0).then(e=>{e&&lr()}).catch(M.onError);return}lr();return}if(N&&N.editingPartition===e){F();return}if(N?.dirty){ha(`Discard unsaved changes?`,`You have unsaved changes for "${N.editingPartition||`new partition`}". Loading "${e}" will discard them.`,`Discard and load`,!0).then(t=>{t&&ur(e).catch(M.onError)}).catch(M.onError);return}ur(e).catch(M.onError)}function lr(){N=dr(),Zn=[],Qn=[],vr(``),F()}function F(){if(!document.getElementById(`builderPanel`))return;let e=M.getSelectedPartition();if(!N){if(e){ur(e).catch(M.onError);return}zr();return}if(e&&N.editingPartition&&e!==N.editingPartition&&!N.isNew){if(!N.dirty){ur(e).catch(M.onError);return}ir!==e&&(ir=e,ha(`Unsaved changes`,`You are editing "${N.editingPartition}" with unsaved changes. Switch to "${e}"?`,`Switch`,!0).then(t=>{t&&(N=null,ur(e).catch(M.onError))}).catch(M.onError))}if(!Wn){Br(),sr().then(()=>F()).catch(M.onError);return}Xn!==void 0&&(window.clearTimeout(Xn),Xn=void 0),Ur(),Qr(),ei(),Ci(),da()}async function ur(e){await sr();let t=await v(`/api/partitions/${encodeURIComponent(e)}`);rr=t?.assignments??null,N=fr(e,t),Zn=[],Qn=[],qn=[],nr.clear(),vr(e),F()}function dr(){return rr=null,{editingPartition:``,isNew:!0,partitionVersionID:``,partition:{apiVersion:`guardian/v1alpha1`,kind:`Partition`,metadata:{name:``},spec:{deletionPolicy:`orphan`,reconciliation:{mode:`auto`,interval:`15m`}}},intents:[],selection:{kind:`partition`},dirty:!1}}function fr(e,t){let n=JSON.parse(JSON.stringify(t?.partition?.manifest??{}));n.apiVersion=n.apiVersion||`guardian/v1alpha1`,n.kind=n.kind||`Partition`,n.metadata=n.metadata??{name:e},n.metadata.name=n.metadata.name||e,n.spec=n.spec??{},n.spec.reconciliation=n.spec.reconciliation??{mode:`auto`,interval:`15m`};let r=(t?.intents??[]).map(e=>{let t=JSON.parse(JSON.stringify(e?.manifest??{})),n=t.spec??{},r=n.assets??[],i={uid:t.metadata?.name??e?.name??`intent`,name:t.metadata?.name??e?.name??`intent`,isNew:!1,dirty:!1,expectedVersionID:e?.manifestVersionID??``,intentType:n.intentType||`standard`,targetPusher:n.targetPusher||``,target:n.target??{},joins:[...n.joins??[]],locked:!!n.locked,hints:JSON.parse(JSON.stringify(n.hints??[])),assets:r,positions:{}};return Cr(i),i});return{editingPartition:e,isNew:!1,partitionVersionID:t?.partition?.manifestVersionID??``,partition:n,intents:r,selection:r.length?{kind:`intent`,intentUid:r[0].uid}:{kind:`partition`},dirty:!1}}function pr(e){return{apiVersion:`guardian/v1alpha1`,kind:`Intent`,metadata:{name:e.name},spec:{intentType:e.intentType||`standard`,joins:e.joins.length?[...e.joins]:void 0,targetPusher:e.targetPusher,target:hr(e.target),locked:e.locked,hints:e.hints?.length?e.hints:void 0,assets:e.assets.map(e=>mr(e))}}}function mr(e){let t={type:e.type,name:e.name,properties:e.properties??{}};return e.version&&(t.version=e.version),e.dependsOn?.length&&(t.dependsOn=[...e.dependsOn]),e.hints?.length&&(t.hints=e.hints),e.payload&&Object.keys(e.payload).length&&(t.payload=e.payload),e.skip&&(t.skip=!0),t}function hr(e){let t={};for(let n of[`cluster`,`namespace`,`region`,`account`]){let r=e?.[n];r&&String(r).trim()&&(t[n]=String(r).trim())}return Object.keys(t).length?t:void 0}function gr(){let e=N.intents.filter(e=>!e.isNew).map(e=>e.name),t=new Set(N.intents.map(e=>e.name)),n=e.filter(e=>!t.has(e)).length>0,r=N.intents.filter(e=>n||e.isNew||e.dirty).map(e=>({manifest:pr(e),expectedVersionID:e.expectedVersionID||void 0}));return{partition:N.partition,partitionExpectedVersionID:N.partitionVersionID||void 0,intents:r,removeMissingIntents:n}}function I(e){N&&(N.dirty=!0,e&&(e.dirty=!0),Hr(),_r(),la(),Xn!==void 0&&window.clearTimeout(Xn),Xn=window.setTimeout(()=>{Xn=void 0,ei(),da()},500))}function _r(){N&&(Yn!==void 0&&window.clearTimeout(Yn),Yn=window.setTimeout(()=>{try{let e=Ln+(N.editingPartition||`__new__`);localStorage.setItem(e,JSON.stringify({draft:N,savedAt:Date.now()}))}catch{}},400))}function vr(e){try{$n=!!localStorage.getItem(Ln+(e||`__new__`))}catch{$n=!1}}function yr(){if(N)try{let e=localStorage.getItem(Ln+(N.editingPartition||`__new__`));if(!e)return;let t=JSON.parse(e);if(!t?.draft)return;N=t.draft,$n=!1,qn=[],F(),M.onToast(`Draft restored`,`success`)}catch(e){M.onError(e)}}function br(){if(!N)return;let e=N.editingPartition;ha(`Discard changes?`,`This removes your unsaved edits and reloads the saved manifests.`,`Discard`,!0).then(t=>{if(t){try{localStorage.removeItem(Ln+(e||`__new__`))}catch{}$n=!1,Zn=[],Qn=[],qn=[],e?ur(e).catch(M.onError):(N=dr(),F())}}).catch(M.onError)}function L(){N&&(Zn.push(JSON.stringify(N)),Zn.length>60&&Zn.shift(),Qn=[])}function xr(){!N||!Zn.length||(Qn.push(JSON.stringify(N)),N=JSON.parse(Zn.pop()),F())}function Sr(){!N||!Qn.length||(Zn.push(JSON.stringify(N)),N=JSON.parse(Qn.pop()),F())}function Cr(e){let t=wr(e.assets),n=new Map(e.assets.map(e=>[e.name,e])),r=new Set(e.assets.map(e=>e.name)),i=e=>{let t=n.get(e);if(!t)return[];let i=new Set;for(let e of t.dependsOn??[])r.has(e)&&i.add(e);for(let n of R(t.type))for(let a of Or(t,n))r.has(a)&&a!==e&&i.add(a);return[...i]},a=new Map,o=new Set,s=e=>{let t=a.get(e);if(t!==void 0)return t;if(o.has(e))return 0;o.add(e);let n=0;for(let t of i(e))n=Math.max(n,s(t)+1);return o.delete(e),a.set(e,n),n},c=new Map;for(let e of t){let t=s(e);c.has(t)||c.set(t,[]),c.get(t).push(e)}let l=0;for(let t of[...c.keys()].sort((e,t)=>e-t)){let r=c.get(t);for(let t=0;t<r.length;t+=An){let i=70;for(let a of r.slice(t,t+An))e.positions[a]={x:20+l*(Dn+kn),y:i},i+=ai(n.get(a))+jn;l++}}}function wr(e){let t=new Set(e.map(e=>e.name)),n=new Map(e.map(e=>[e.name,(e.dependsOn??[]).filter(e=>t.has(e))])),r=[],i=new Set,a=new Set,o=e=>{if(!(a.has(e)||i.has(e))){i.add(e);for(let t of n.get(e)??[])o(t);i.delete(e),a.add(e),r.push(e)}};return e.forEach(e=>o(e.name)),r}function Tr(e){let t=e.assets.map(t=>({asset:t,position:e.positions[t.name]})).filter(e=>!!e.position);if(!t.length)return{x:20,y:70};let n=new Map;for(let e of t)n.set(e.position.x,(n.get(e.position.x)??0)+1);for(let e of[...n.keys()].sort((e,t)=>e-t))if(!((n.get(e)??0)>=An))return{x:e,y:Math.max(...t.filter(t=>t.position.x===e).map(e=>e.position.y+ai(e.asset)))+jn};return{x:Math.max(...t.map(e=>e.position.x+Dn))+kn,y:70}}function Er(e){let t=On;for(let n of e.assets){let r=e.positions[n.name];r&&(t=Math.max(t,r.x+Dn+24))}return Math.round(t)}function Dr(){L(),N?.intents.forEach(e=>Cr(e)),_r(),F()}function R(e){let t=Kn.get(e);if(t)return t;let n=Hn.get(e),r=[];for(let t of n?.fields??[])if(t.control===`asset-ref`||t.control===`asset-refs`){let n={key:t.path,path:t.path,label:t.title,refTypes:t.refTypes??[],many:t.control===`asset-refs`};e===`LoadBalancer`&&t.path===`targets`&&(n.special=`targets`),e===`TraefikRoute`&&t.path===`target`&&(n.special=`traefikTarget`),r.push(n)}return e===`Compute`&&(r.push({key:`volumeMounts`,path:`volumeMounts`,label:`Volume`,refTypes:[`Volume`],many:!0,special:`volumeMounts`}),r.push({key:`configMounts`,path:`configMounts`,label:`Config`,refTypes:[`Config`],many:!0,special:`configMounts`}),r.push({key:`databaseRefs`,path:`env`,label:`Database`,refTypes:[`Database`,`SQLDatabase`],many:!0,special:`envRef`,envKey:`DATABASE_URL`,envOutput:`url`}),r.push({key:`objectStoreRefs`,path:`env`,label:`Object storage`,refTypes:[`ObjectStore`],many:!0,special:`envRef`,envKey:`OBJECT_STORE_ENDPOINT`,envOutput:`endpoint`})),Kn.set(e,r),r}function Or(e,t){let n=e.properties??{};if(t.special===`volumeMounts`||t.special===`configMounts`){let e=t.special;return B(n[e]).map(t=>String(t?.[e===`volumeMounts`?`volume`:`config`]??``)).filter(Boolean)}if(t.special===`envRef`){let e=t.refTypes.includes(`ObjectStore`)?[`endpoint`,`bucket`]:[t.envOutput||`url`],r=new Set;for(let t of Object.values(n.env??{})){let n=kr.exec(String(t??``));if(!n)continue;let[i,a]=n[2].split(`.`);i&&e.includes(a)&&r.add(i)}return[...r]}let r=n[t.path];return t.many?B(r).map(e=>String(e)).filter(Boolean):r?[String(r)]:[]}var kr=/\$\{intent\.([a-zA-Z0-9-]+)\.outputs\.([a-zA-Z0-9_.-]+)\}/;function Ar(e){let t=kr.exec(e);return t?t[2].split(`.`)[0]??``:``}function jr(e,t,n){if(typeof e==`string`){let r=`\${intent.${t}.outputs.`;return e.split(r).join(`\${intent.${n}.outputs.`)}if(Array.isArray(e))return e.map(e=>jr(e,t,n));if(e&&typeof e==`object`){let r={};for(let[i,a]of Object.entries(e))r[i]=jr(a,t,n);return r}return e}function Mr(e){return e.refTypes.length?e.refTypes.join(` or `):`asset`}function Nr(e,t){return!e.refTypes.length||e.refTypes.includes(t)}function Pr(e,t,n,r,i){let a=t.properties??={};if(n.special===`volumeMounts`){let e=B(a.volumeMounts);e.some(e=>e?.volume===r.name)||e.push({volume:r.name,path:i?.path||`/mnt/${r.name}`,readOnly:!!i?.readOnly}),a.volumeMounts=e}else if(n.special===`configMounts`){let e=B(a.configMounts);e.some(e=>e?.config===r.name)||e.push({config:r.name,path:i?.path||`/etc/${r.name}`,readOnly:!!i?.readOnly}),a.configMounts=e}else if(n.special===`envRef`){let t=z(e.targetPusher),i=r.type===`ObjectStore`&&(t===`aws`||t===`gcp`)?`bucket`:n.envOutput||`url`,o=r.type===`ObjectStore`&&t===`aws`?`S3_BUCKET`:r.type===`ObjectStore`&&t===`gcp`?`GCS_BUCKET`:n.envKey||`VALUE`,s=`\${intent.${e.name}.outputs.${r.name}.${i}}`,c={...a.env??{}};Object.values(c).some(e=>Ar(String(e??``))===r.name)||(c[o]!==void 0&&(o=`${r.name.toUpperCase().replace(/[^A-Z0-9]+/g,`_`)}_${o}`),c[o]=s,a.env=c)}else if(n.many){let e=B(a[n.path]).map(e=>String(e));e.includes(r.name)||e.push(r.name),a[n.path]=e}else a[n.path]=r.name;if(n.special===`traefikTarget`&&i?.portName&&(a.portName=i.portName),n.special===`targets`){let e=B(a.listeners),t=B(r.properties?.ports),n=i?.portName?t.find(e=>String(e?.name)===i.portName):t[0],o=Number(n?.port??n?.containerPort??0);o>0&&!e.some(e=>Number(e?.port)===o)&&(e.push({name:n?.name||`http`,port:o,protocol:n?.protocol||`http`,description:`Route to ${r.name}`}),a.listeners=e)}Ir(t,r.name)}function Fr(e,t,n){let r=e.properties??{};if(t.special===`volumeMounts`)r.volumeMounts=B(r.volumeMounts).filter(e=>e?.volume!==n);else if(t.special===`configMounts`)r.configMounts=B(r.configMounts).filter(e=>e?.config!==n);else if(t.special===`envRef`){let e={...r.env??{}};for(let[t,r]of Object.entries(e))Ar(String(r??``))===n&&delete e[t];Object.keys(e).length?r.env=e:delete r.env}else if(t.many){let e=B(r[t.path]).map(e=>String(e)).filter(e=>e!==n);e.length?r[t.path]=e:delete r[t.path]}else String(r[t.path]??``)===n&&(delete r[t.path],t.special===`traefikTarget`&&delete r.portName);Lr(e)}function Ir(e,t){let n=B(e.dependsOn).map(e=>String(e));n.includes(t)||n.push(t),e.dependsOn=n}function Lr(e){let t=R(e.type),n=new Set;for(let r of t)for(let t of Or(e,r))n.add(t);let r=B(e.dependsOn).map(e=>String(e)).filter(e=>n.has(e));r.length?e.dependsOn=r:delete e.dependsOn}function Rr(e){return B(e.properties?.ports).map(e=>({name:String(e?.name??``),port:Number(e?.port??e?.containerPort??0)})).filter(e=>e.port>0)}function zr(){Vr(`Select a partition`);let e=document.getElementById(`builderCanvasContent`);e&&(e.innerHTML=`
      <div class="builder-empty">
        <h3>Build a partition visually</h3>
        <p>Pick a partition from the sidebar to edit it, or start a new one. Drag assets from the palette onto intent lanes and connect them.</p>
        <button class="btn-primary" id="builderEmptyNew">New partition</button>
      </div>`,document.getElementById(`builderEmptyNew`)?.addEventListener(`click`,()=>cr())),Qr();let t=document.getElementById(`builderInspector`);t&&(t.innerHTML=`<div class="builder-inspector-empty">Select a partition or create a new one.</div>`),da(),Hr()}function Br(){let e=document.getElementById(`builderCanvasContent`);e&&(e.innerHTML=`<div class="builder-empty"><p>Loading catalog…</p></div>`)}function Vr(e){let t=document.getElementById(`builderPartitionLabel`);t&&(t.textContent=e)}function Hr(){let e=document.getElementById(`builderDirtyBadge`);e&&e.classList.toggle(`hidden`,!N?.dirty);let t=document.getElementById(`builderRestoreDraft`);t&&t.classList.toggle(`hidden`,!$n);let n=document.getElementById(`builderSave`);n&&(n.disabled=!N);let r=document.getElementById(`builderDiscard`);r&&(r.disabled=!N);let i=document.getElementById(`builderStatusText`);i&&(N?.isNew?i.textContent=`New partition`:N?i.textContent=N.dirty?`Editing · unsaved changes`:`Editing saved manifests`:i.textContent=``)}function Ur(){Vr(N?.isNew?N.partition.metadata.name||`New partition`:N?.editingPartition||`Partition`),Hr(),Kr(),qr()}var Wr=`guardian.builder.tutorial.hidden`,Gr=!1;function Kr(){let e=document.querySelector(`.builder-topbar-actions`);if(!e||document.getElementById(`builderTutorialHelp`))return;let t=document.createElement(`button`);t.id=`builderTutorialHelp`,t.type=`button`,t.className=`btn-ghost`,t.title=`Builder tutorial`,t.setAttribute(`aria-label`,`Builder tutorial`),t.textContent=`?`,t.addEventListener(`click`,Jr),e.prepend(t)}function qr(){if(!(Gr||!N)){Gr=!0;try{if(localStorage.getItem(Wr)===`1`)return}catch{}Jr()}}function Jr(){if(document.getElementById(`builderTutorialOverlay`))return;let e=document.createElement(`div`);e.id=`builderTutorialOverlay`,e.className=`builder-modal-overlay`,e.innerHTML=`
    <div class="builder-modal" role="dialog" aria-modal="true" aria-labelledby="builderTutorialTitle">
      <h3 id="builderTutorialTitle">Builder tutorial</h3>
      <p>From empty canvas to a saved partition in four steps.</p>
      <ol class="builder-tutorial-steps">
        <li><b>Add an intent</b> and set its target pusher and placement. The palette follows the pusher, and each type says who supports it.</li>
        <li><b>Drag or click assets</b> from the palette into the lane. Unsupported types are dimmed with the reason and the pusher kinds that do support them.</li>
        <li><b>Connect</b> consumers to providers: drag from a socket on a card, or open the inspector and use “+ Connect”. Volumes, Configs and Networks are providers.</li>
        <li><b>Fix the Problems strip</b> at the bottom, then <b>Save</b>. Open the inspector's Raw YAML when you need full control.</li>
      </ol>
      <p class="builder-muted">Reopen this from the <b>?</b> button in the toolbar any time.</p>
      <div class="builder-modal-actions">
        <button class="btn-ghost" id="builderTutorialHide">Don't show again</button>
        <button class="btn-primary" id="builderTutorialClose">Got it</button>
      </div>
    </div>`,document.body.appendChild(e);let t=()=>e.remove();document.getElementById(`builderTutorialClose`)?.addEventListener(`click`,t),document.getElementById(`builderTutorialHide`)?.addEventListener(`click`,()=>{try{localStorage.setItem(Wr,`1`)}catch{}t()}),e.addEventListener(`click`,n=>{n.target===e&&t()}),document.addEventListener(`keydown`,e=>{e.key===`Escape`&&t()},{once:!0})}function Yr(e){return e.category===`Network`&&(e.type===`LoadBalancer`||e.type===`TraefikRoute`)?`Load balancing`:``}function Xr(e,t,n){let r=t!==null&&!t.includes(e.type),i=r?$r(e.type,n):e.description;return`
    <button class="builder-palette-item${r?` unsupported`:``}" ${r?`aria-disabled="true"`:`draggable="true"`} data-asset-type="${b(e.type)}" title="${y(i)}">
      <span class="builder-palette-icon">${y(e.icon||`•`)}</span>
      <span class="builder-palette-copy"><b>${y(e.title)}</b><small>${y(i)}</small></span>
      ${r?`<span class="builder-palette-badge">unsupported</span>`:``}
    </button>`}function Zr(e){let t=`${e.assets.length} asset${e.assets.length===1?``:`s`}${e.description?` · ${e.description}`:``}`;return`
    <div class="builder-template-item" data-template-id="${b(e.id)}" title="${b(e.description||`Insert "${e.name}" as a new intent`)}">
      <span class="builder-palette-icon">📋</span>
      <span class="builder-palette-copy"><b>${y(e.name)}</b><small>${y(t)}</small></span>
      <button class="builder-template-delete" data-delete-template="${b(e.id)}" title="Delete template">×</button>
    </div>`}function Qr(){let e=document.getElementById(`builderPaletteList`);if(!e)return;let t=document.getElementById(`builderPaletteSearch`)?.value?.trim().toLowerCase()??``,n=Vn.filter(e=>!t||e.title.toLowerCase().includes(t)||e.type.toLowerCase().includes(t)||(e.category??``).toLowerCase().includes(t)),r=new Map;for(let e of n){let t=e.category||`Other`,n=Yr(e);r.has(t)||r.set(t,new Map);let i=r.get(t);i.has(n)||i.set(n,[]),i.get(n).push(e)}let i=xi()??N?.intents[0],a=i?z(i.targetPusher):``,o=a?A[a]??A.other:null,s=[],c=t?P.filter(e=>e.name.toLowerCase().includes(t)||e.description.toLowerCase().includes(t)):P;c.length&&s.push(`<div class="builder-palette-group"><div class="builder-palette-group-title">Templates</div>${c.map(Zr).join(``)}</div>`);for(let[e,t]of r){s.push(`<div class="builder-palette-group"><div class="builder-palette-group-title">${y(e)}</div>`);for(let e of t.get(``)??[])s.push(Xr(e,o,a));for(let[e,n]of t)if(e){s.push(`<div class="builder-palette-subgroup"><div class="builder-palette-subgroup-title">${y(e)}</div>`);for(let e of n)s.push(Xr(e,o,a));s.push(`</div>`)}s.push(`</div>`)}s.length||s.push(`<div class="builder-palette-empty">No asset types match.</div>`),e.innerHTML=s.join(``),e.querySelectorAll(`.builder-palette-item`).forEach(e=>{if(e.classList.contains(`unsupported`)){e.addEventListener(`click`,()=>{let t=xi()??N?.intents[0];t&&M.onToast($r(e.dataset.assetType,z(t.targetPusher)),`info`)});return}e.addEventListener(`dragstart`,t=>{t.dataTransfer?.setData(`text/plain`,e.dataset.assetType),t.dataTransfer?.setData(`application/x-guardian-asset`,e.dataset.assetType),t.dataTransfer&&(t.dataTransfer.effectAllowed=`copy`)}),e.addEventListener(`click`,()=>{let t=xi()??N?.intents[0];if(!t){M.onToast(`Add an intent first, then drop assets onto it.`,`info`);return}Li(t.uid,e.dataset.assetType)})}),e.querySelectorAll(`[data-template-id]`).forEach(e=>{e.addEventListener(`click`,t=>{t.target.closest(`[data-delete-template]`)||Ji(e.dataset.templateId)})}),e.querySelectorAll(`[data-delete-template]`).forEach(e=>{e.addEventListener(`click`,t=>{t.stopPropagation(),qi(e.dataset.deleteTemplate)})})}function $r(e,t){let n=j[t]??t??`this`,r=Object.keys(A).filter(t=>t!==`other`&&A[t].includes(e)).map(e=>j[e]??e);return r.length?`${e} is not supported by ${n} pushers yet. Available with: ${r.join(`, `)}.`:`${e} is not supported by ${n} pushers yet.`}function ei(){let e=document.getElementById(`builderCanvasContent`);if(!e||!N)return;let t=document.getElementById(`builderCanvas`),n=t?.scrollLeft??0,r=t?.scrollTop??0,i=[];N.intents.forEach(e=>{i.push(ti(e))}),i.push(`
    <button class="builder-add-lane" id="builderAddLane">
      <span>+</span>
      <b>New intent</b>
      <small>Group assets that deploy together to one pusher.</small>
    </button>`),e.innerHTML=`<svg id="builderEdgeLayer" class="builder-edge-layer" xmlns="http://www.w3.org/2000/svg"></svg>${i.join(``)}`,di(),ci(),window.requestAnimationFrame(()=>{ci(),t&&(t.scrollLeft=n,t.scrollTop=r)})}function ti(e){let t=z(e.targetPusher),n=e.targetPusher||`no pusher`,r=Ai(e),i=aa(e),a=e.assets.map(n=>ni(e,n,t)).join(``);return`
    <section class="builder-lane${N?.selection.kind===`intent`&&N.selection.intentUid===e.uid?` selected`:``}" data-intent-uid="${b(e.uid)}" style="width:${Er(e)}px">
      <header class="builder-lane-header" data-intent-uid="${b(e.uid)}">
        <div class="builder-lane-title-row">
          <input class="builder-lane-name" data-intent-uid="${b(e.uid)}" value="${y(e.name)}" aria-label="Intent name">
          <span class="builder-kind-badge kind-${b(t)}">${y(j[t]??t)}</span>
        </div>
        <div class="builder-lane-sub">
          <button class="builder-pusher-button" data-intent-uid="${b(e.uid)}" data-action="pick-pusher" title="Assign this intent to a pusher">
            ${y(n)}${r?` · ${y(r)}`:``}
          </button>
          <span class="builder-lane-count">${e.assets.length} asset${e.assets.length===1?``:`s`}${i?` · ${i} incompatible`:``}</span>
        </div>
      </header>
      <div class="builder-lane-body" data-intent-uid="${b(e.uid)}" style="min-height:${ii(e)}px">
        ${a}
      </div>
    </section>`}function ni(e,t,n){let r=Hn.get(t.type),i=R(t.type),a=e.positions[t.name]??Tr(e),o=ra(e,t),s=A[n]?.includes(t.type)??!0,c=N?.selection.kind===`asset`&&N.selection.intentUid===e.uid&&N.selection.assetName===t.name,l=ai(t),u=t.type===`Compute`?B(t.properties?.ports).slice(0,3):[],d=i.map(n=>{let r=Or(t,n),i=r.map(r=>`
      <span class="builder-socket-chip ${na(e,n,r)?``:`missing`}" data-intent-uid="${b(e.uid)}" data-asset="${b(t.name)}" data-connector="${b(n.key)}" data-ref="${b(r)}" title="Disconnect ${b(r)}">${y(r)} <b>×</b></span>`).join(``);return`
      <div class="builder-socket${r.length===0?` empty`:``}" data-intent-uid="${b(e.uid)}" data-asset="${b(t.name)}" data-connector="${b(n.key)}" title="${y(`${n.label}: connect to ${Mr(n)}`)}">
        <span class="builder-socket-dot"></span>
        <span class="builder-socket-label">${y(n.label)}</span>
        <span class="builder-socket-refs">${i||`<span class="builder-socket-placeholder">drag to ${y(Mr(n).toLowerCase())}</span>`}</span>
      </div>`}).join(``),f=u.map(e=>`
    <div class="builder-port-row"><span class="builder-port-dot"></span>${y(String(e?.name??`port`))}<span class="builder-port-number">:${y(String(e?.port??e?.containerPort??`?`))}</span></div>`).join(``),p=o[0]?.message??zn[t.type]??r?.description??``,m=`<div class="builder-node-hint${o.length?` error`:``}">${y(p)}</div>`,h=o.length||!s;return`
    <div class="builder-node${c?` selected`:``}${h?` has-warning`:``}" data-intent-uid="${b(e.uid)}" data-asset="${b(t.name)}" style="transform:translate(${a.x}px,${a.y}px);width:${Dn}px;height:${l}px">
      <div class="builder-node-header">
        <span class="builder-node-icon">${y(r?.icon??`•`)}</span>
        <span class="builder-node-title">${y(t.name)}</span>
        ${h?`<span class="builder-node-warning" title="${b(ri(t,n)||o[0]?.message||``)}">!</span>`:``}
        <span class="builder-node-type">${y(r?.title??t.type)}</span>
      </div>
      ${f?`<div class="builder-node-ports">${f}</div>`:``}
      <div class="builder-node-sockets">${d}</div>
      ${m}
    </div>`}function ri(e,t){return A[t]?.includes(e.type)?``:`${e.type} is not supported by ${j[t]??t} pushers.`}function ii(e){let t=260;for(let n of e.assets){let r=e.positions[n.name];r&&(t=Math.max(t,r.y+ai(n)+40))}return t}function ai(e){let t=e.type===`Compute`?Math.min(3,B(e.properties?.ports).length):0,n=R(e.type).length;return Mn+t*Nn+n*Pn+20+Fn}function oi(e,t){let n=R(e.type).findIndex(e=>e.key===t),r=e.type===`Compute`?Math.min(3,B(e.properties?.ports).length):0;return Mn+8+r*Nn+Math.max(0,n)*Pn+Pn/2}function si(){let e=new Map,t=document.getElementById(`builderCanvasContent`);return t&&t.querySelectorAll(`.builder-lane`).forEach(t=>{let n=t.querySelector(`.builder-lane-body`);e.set(t.dataset.intentUid,{left:t.offsetLeft,top:t.offsetTop,bodyTop:n?.offsetTop??0,width:t.offsetWidth})}),e}function ci(){let e=document.getElementById(`builderEdgeLayer`),t=document.getElementById(`builderCanvasContent`);if(!e||!t||!N)return;let n=si(),r=[];for(let e of N.intents){let t=n.get(e.uid);if(!t)continue;let i=n=>{let r=e.positions[n];return r?{x:t.left+r.x,y:t.bodyTop+r.y}:null};for(let t of e.assets){let n=i(t.name);if(n)for(let a of R(t.type))Or(t,a).forEach((o,s)=>{let c=e.assets.find(e=>e.name===o),l=i(o);if(!l)return;let u=l.y+Mn/2,d=l.x+Dn,f=n.y+oi(t,a.key)+s*2,p=n.x,m=Math.max(50,Math.abs(p-d)/2),h=c&&Nr(a,c.type)?``:` invalid`;r.push(`<path class="builder-edge${h}" d="M ${d} ${u} C ${d+m} ${u}, ${p-m} ${f}, ${p} ${f}" />`)})}}for(let e of N.intents){let t=n.get(e.uid);if(t)for(let i of e.joins){let e=N.intents.find(e=>e.name===i);if(!e)continue;let a=n.get(e.uid);if(!a)continue;let o=a.left+a.width,s=a.top+26,c=t.left,l=t.top+26,u=Math.max(40,Math.abs(c-o)/2);r.push(`<path class="builder-edge join" d="M ${o} ${s} C ${o+u} ${s}, ${c-u} ${l}, ${c} ${l}" />`)}}if(er){let e=ui(er);e&&r.push(`<path class="builder-edge pending" data-pending="1" d="M ${e.x} ${e.y} L ${li.x} ${li.y}" />`)}e.setAttribute(`width`,String(t.scrollWidth)),e.setAttribute(`height`,String(t.scrollHeight)),e.innerHTML=r.join(``)}var li={x:0,y:0};function ui(e){let t=N?.intents.find(t=>t.uid===e.intentUid);if(!t)return null;let n=t.assets.find(t=>t.name===e.assetName);if(!n)return null;let r=t.positions[n.name],i=si().get(t.uid);return!r||!i?null:{x:i.left+r.x+Dn,y:i.bodyTop+r.y+oi(n,e.connector.key)}}function di(){let e=document.getElementById(`builderCanvasContent`);e&&(e.querySelectorAll(`.builder-lane-name`).forEach(e=>{e.addEventListener(`change`,()=>Yi(e.dataset.intentUid,e.value)),e.addEventListener(`keydown`,t=>{t.key===`Enter`&&e.blur()})}),e.querySelectorAll(`[data-action="pick-pusher"]`).forEach(e=>{e.addEventListener(`click`,()=>ea(e.dataset.intentUid))}),e.querySelectorAll(`.builder-lane`).forEach(e=>{e.addEventListener(`click`,t=>{t.target.closest(`button, input, select, textarea, .builder-node, .builder-socket`)||Ii(e.dataset.intentUid)})}),e.querySelectorAll(`.builder-node`).forEach(e=>{fi(e)}),e.querySelectorAll(`.builder-socket`).forEach(e=>{e.addEventListener(`pointerdown`,t=>{if(t.target.closest(`.builder-socket-chip`))return;t.preventDefault(),t.stopPropagation();let n=e.dataset.intentUid,r=e.dataset.asset,i=e.dataset.connector,a=N?.intents.find(e=>e.uid===n),o=a?.assets.find(e=>e.name===r),s=o?R(o.type).find(e=>e.key===i):void 0;!a||!o||!s||mi(n,r,s,t)})}),e.querySelectorAll(`.builder-socket-chip`).forEach(e=>{e.addEventListener(`click`,t=>{t.stopPropagation(),bi(e.dataset.intentUid,e.dataset.asset,e.dataset.connector,e.dataset.ref)})}),e.querySelectorAll(`.builder-lane-body`).forEach(e=>{e.addEventListener(`dragover`,t=>{t.preventDefault(),t.dataTransfer&&(t.dataTransfer.dropEffect=`copy`),e.classList.add(`drag-over`)}),e.addEventListener(`dragleave`,()=>e.classList.remove(`drag-over`)),e.addEventListener(`drop`,t=>{t.preventDefault(),e.classList.remove(`drag-over`);let n=t.dataTransfer?.getData(`application/x-guardian-asset`)||t.dataTransfer?.getData(`text/plain`);if(!n||!Hn.has(n))return;let r=e.getBoundingClientRect(),i={x:Math.max(8,t.clientX-r.left-Dn/2),y:Math.max(8,t.clientY-r.top-Mn/2)};Li(e.dataset.intentUid,n,i)})}),document.getElementById(`builderAddLane`)?.addEventListener(`click`,()=>Hi()))}function fi(e){let t=e.dataset.intentUid,n=e.dataset.asset,r=!1,i=!1,a=0,o=0,s=0,c=0,l=null;e.addEventListener(`pointerdown`,l=>{let u=l.target;if(l.button!==0||u.closest(`input, button, .builder-socket, .builder-socket-chip`))return;r=!0,i=!1,a=l.clientX,o=l.clientY;let d=(N?.intents.find(e=>e.uid===t))?.positions[n]??{x:0,y:0};s=d.x,c=d.y,e.setPointerCapture(l.pointerId),l.stopPropagation()}),e.addEventListener(`pointermove`,u=>{if(!r)return;let d=u.clientX-a,f=u.clientY-o;if(!i&&Math.abs(d)<3&&Math.abs(f)<3)return;i=!0;let p=N?.intents.find(e=>e.uid===t);if(!p)return;let m={x:Math.max(6,s+d),y:Math.max(6,c+f)};p.positions[n]=m,e.style.transform=`translate(${m.x}px,${m.y}px)`,e.classList.add(`dragging`),ci();let h=pi(u.clientX,u.clientY,t);h!==l&&(l=h,document.querySelectorAll(`.builder-lane`).forEach(e=>e.classList.toggle(`drop-target`,e.dataset.intentUid===h))),u.stopPropagation()}),e.addEventListener(`pointerup`,a=>{if(r){if(r=!1,e.releasePointerCapture(a.pointerId),e.classList.remove(`dragging`),document.querySelectorAll(`.builder-lane`).forEach(e=>e.classList.remove(`drop-target`)),i){let e=pi(a.clientX,a.clientY,t);e&&e!==t?Vi(t,e,n):(_r(),Fi(t,n))}else Fi(t,n);a.stopPropagation()}}),e.addEventListener(`click`,e=>{if(!e.target.closest(`input, button, .builder-socket, .builder-socket-chip`)&&!i){if(tr){e.stopPropagation(),vi(t,n);return}Fi(t,n)}})}function pi(e,t,n){let r=document.elementsFromPoint(e,t);for(let e of r){let t=e.closest?.(`.builder-lane`);if(t&&t.dataset.intentUid!==n)return t.dataset.intentUid??null}return null}function mi(e,t,n,r){er={intentUid:e,assetName:t,connector:n},li={x:0,y:0};let i=ui(er);i&&(li={x:i.x,y:i.y}),document.body.classList.add(`builder-connecting`),hi(e,t,n),ci();let a=e=>{let t=document.getElementById(`builderCanvasContent`);if(!t)return;let n=t.getBoundingClientRect();li={x:e.clientX-n.left,y:e.clientY-n.top},ci()},o=e=>{window.removeEventListener(`pointermove`,a),window.removeEventListener(`pointerup`,o),_i(e)};window.addEventListener(`pointermove`,a),window.addEventListener(`pointerup`,o),r.stopPropagation()}function hi(e,t,n){document.querySelectorAll(`.builder-node`).forEach(r=>{let i=r.dataset.intentUid===e,a=(N?.intents.find(e=>e.uid===r.dataset.intentUid))?.assets.find(e=>e.name===r.dataset.asset),o=i&&r.dataset.asset!==t&&!!a&&Nr(n,a.type);r.classList.toggle(`connect-target`,o),r.classList.toggle(`connect-invalid`,i&&!o&&r.dataset.asset!==t)})}function gi(){document.querySelectorAll(`.builder-node`).forEach(e=>e.classList.remove(`connect-target`,`connect-invalid`)),document.body.classList.remove(`builder-connecting`)}function _i(e){let t=er;if(er=null,gi(),!t)return;let n=document.elementFromPoint(e.clientX,e.clientY)?.closest(`.builder-node`);if(!n){F();return}yi(t.intentUid,t.assetName,t.connector,n.dataset.intentUid,n.dataset.asset)}function vi(e,t){let n=tr;n&&(tr=null,gi(),yi(n.intentUid,n.assetName,n.connector,e,t))}async function yi(e,t,n,r,i){if(e!==r){M.onToast(`Assets can only reference others in the same intent.`,`error`),F();return}let a=N?.intents.find(t=>t.uid===e),o=a?.assets.find(e=>e.name===t),s=a?.assets.find(e=>e.name===i);if(!a||!o||!s)return;if(o===s){M.onToast(`An asset cannot connect to itself.`,`error`),F();return}if(!Nr(n,s.type)){M.onToast(`${n.label} needs a ${Mr(n)}.`,`error`),F();return}let c={};if(n.special===`targets`||n.special===`traefikTarget`){let e=Rr(s);if(e.length>1){let t=await ma({title:n.special===`targets`?`Route to which port?`:`Expose which port?`,description:`${s.name} exposes ${e.length} ports.`,fields:[{name:`portName`,label:`Port`,type:`select`,options:e.map(e=>({value:e.name,label:`${e.name} :${e.port}`}))}],actions:[{key:`cancel`,label:`Cancel`},{key:`ok`,label:`Connect`,primary:!0}]});if(!t||t.action!==`ok`){F();return}c.portName=String(t.values.portName??``)}else e.length===1&&(c.portName=e[0].name)}L(),Pr(a,o,n,s,c),I(a),F(),M.onToast(`Connected ${s.name} → ${o.name}`,`success`)}function bi(e,t,n,r){let i=N?.intents.find(t=>t.uid===e),a=i?.assets.find(e=>e.name===t),o=a?R(a.type).find(e=>e.key===n):void 0;!i||!a||!o||(L(),Fr(a,o,r),I(i),F())}function xi(){if(N&&(N.selection.kind===`intent`||N.selection.kind===`asset`))return N.intents.find(e=>e.uid===N.selection.intentUid)}function Si(){let e=xi();if(!e||N?.selection.kind!==`asset`)return;let t=e.assets.find(e=>e.name===N.selection.assetName);return t?{intent:e,asset:t}:void 0}function Ci(){let e=document.getElementById(`builderInspector`);if(!(!e||!N)){if(N.selection.kind===`asset`){let t=Si();if(t){Di(e,t.intent,t.asset);return}}if(N.selection.kind===`intent`){let t=xi();if(t){Ei(e,t);return}}wi(e)}}function wi(e){let t=N.partition,n=N.isNew;e.innerHTML=`
    <div class="builder-inspector-scroll">
      <div class="builder-inspector-head">
        <span class="builder-inspector-icon">📦</span>
        <div>
          <div class="builder-inspector-title">${n?`New partition`:y(t.metadata.name)}</div>
          <div class="builder-inspector-sub">Partition settings</div>
        </div>
      </div>
      <section class="builder-inspector-section">
        <h4>Identity</h4>
        ${n?`
        <label class="builder-field"><span>Name</span>
          <input id="builderPartitionName" class="search-input" value="${y(t.metadata.name)}" placeholder="my-partition">
          <small>Lowercase letters, digits, and dashes.</small>
        </label>`:``}
      </section>
      <section class="builder-inspector-section">
        <h4>Lifecycle</h4>
        <label class="builder-field"><span>Deletion policy</span>
          <select id="builderDeletionPolicy" class="search-input">
            ${[`orphan`,`destroy`].map(e=>`<option value="${e}"${t.spec.deletionPolicy===e?` selected`:``}>${e}</option>`).join(``)}
          </select>
        </label>
        <label class="builder-field"><span>Reconciliation</span>
          <select id="builderReconcileMode" class="search-input">
            ${[`auto`,`manual`,`readonly`].map(e=>`<option value="${e}"${t.spec.reconciliation?.mode===e?` selected`:``}>${e}</option>`).join(``)}
          </select>
        </label>
        <label class="builder-field"><span>Interval</span>
          <input id="builderReconcileInterval" class="search-input" value="${y(t.spec.reconciliation?.interval??``)}" placeholder="15m">
        </label>
      </section>
      <section class="builder-inspector-section">
        <h4>Defaults</h4>
        <label class="builder-field"><span>Default pusher</span>
          <select id="builderDefaultPusher" class="search-input">${Zi(t.spec.defaults?.targetPusher??``)}</select>
        </label>
      </section>
      <section class="builder-inspector-section">
        <h4>Assignment</h4>
        ${rr?Ti(rr):`
          <div class="builder-assignment-note">Repository assignment is managed in Connections. Save the partition first, then bind a repo.</div>
        `}
        <button id="builderOpenConnections" class="btn-secondary" style="width:100%;margin-top:6px;">Manage in Connections</button>
      </section>
    </div>`;let r=document.getElementById(`builderPartitionName`);r?.addEventListener(`change`,()=>{N.partition.metadata.name=r.value.trim(),N.dirty=!0,_r(),Ur(),la()}),xa(`builderDeletionPolicy`,e=>{N.partition.spec.deletionPolicy=e,N.dirty=!0}),xa(`builderReconcileMode`,e=>{N.partition.spec.reconciliation=N.partition.spec.reconciliation??{},N.partition.spec.reconciliation.mode=e,N.dirty=!0}),xa(`builderReconcileInterval`,e=>{N.partition.spec.reconciliation=N.partition.spec.reconciliation??{},N.partition.spec.reconciliation.interval=e,N.dirty=!0}),xa(`builderDefaultPusher`,e=>{N.partition.spec.defaults=N.partition.spec.defaults??{},N.partition.spec.defaults.targetPusher=e,N.dirty=!0})}function Ti(e){let t=Array.isArray(e?.repos)?e.repos:[],n=Array.isArray(e?.pushers)?e.pushers:[],r=Array.isArray(e?.warnings)?e.warnings:[],i=t[0],a=n.map(e=>`${e.name}${e.registered===!1?` (unregistered)`:``}`).join(`, `)||`no pusher`;return`
    <div class="builder-assignment-block">
      ${i?`
        <div class="builder-assignment-row"><span>Repo</span><code>${y(i.name??``)}</code></div>
        <div class="builder-assignment-row"><span>Partition path</span><code>${y(i.partitionPath??i.repoPath??``)}</code></div>
        <div class="builder-assignment-row"><span>Source path</span><code>${y(i.sourcePath??i.source??``)}</code></div>
        <div class="builder-assignment-row"><span>MonoFS</span><code>${y(i.monofsPath??``)}</code></div>
      `:`<div class="builder-assignment-note">No repository bound yet.</div>`}
      <div class="builder-assignment-row"><span>Pusher</span><code>${y(a)}</code></div>
      ${r.length?`<div class="builder-assignment-warning">${r.map(e=>y(e)).join(`<br>`)}</div>`:``}
    </div>`}function Ei(e,t){let n=z(t.targetPusher),r=ia(t);e.innerHTML=`
    <div class="builder-inspector-scroll">
      <div class="builder-inspector-head">
        <span class="builder-inspector-icon">🗂️</span>
        <div>
          <div class="builder-inspector-title">${y(t.name)}</div>
          <div class="builder-inspector-sub">Intent · ${y(j[n]??n)}</div>
        </div>
      </div>
      <section class="builder-inspector-section">
        <h4>Placement</h4>
        <label class="builder-field"><span>Target pusher</span>
          <div class="builder-inline">
            <select id="builderIntentPusher" class="search-input">${Zi(t.targetPusher)}</select>
            <button class="btn-ghost" id="builderMigratePusher">Migrate…</button>
          </div>
        </label>
        ${Oi(t)}
        ${r.length?`<div class="builder-inspector-warning">${r.length} asset${r.length===1?``:`s`} not supported by this pusher: ${y(r.map(e=>e.name).join(`, `))}</div>`:``}
      </section>
      <section class="builder-inspector-section">
        <h4>Behaviour</h4>
        <label class="builder-field"><span>Type</span>
          <select id="builderIntentType" class="search-input">
            <option value="standard"${t.intentType===`observed`?``:` selected`}>standard</option>
            <option value="observed"${t.intentType===`observed`?` selected`:``}>observed (AWS, report-only)</option>
          </select>
        </label>
        <label class="builder-field checkbox"><input type="checkbox" id="builderIntentLocked"${t.locked?` checked`:``}> <span>Locked (block automatic changes)</span></label>
      </section>
      <section class="builder-inspector-section">
        <h4>Apply after</h4>
        <div class="builder-chip-row">
          ${N.intents.filter(e=>e.uid!==t.uid).map(e=>`
            <label class="builder-chip checkbox"><input type="checkbox" data-join="${b(e.name)}"${t.joins.includes(e.name)?` checked`:``}> ${y(e.name)}</label>`).join(``)||`<span class="builder-muted">No other intents yet.</span>`}
        </div>
      </section>
      <section class="builder-inspector-section">
        <h4>Reuse</h4>
        <button class="btn-ghost" id="builderSaveTemplate">Save as template</button>
        <p class="builder-muted">Templates appear in the palette and can seed a new intent in any partition.</p>
      </section>
      <section class="builder-inspector-section">
        <button class="btn-ghost builder-danger" id="builderDeleteIntent">Delete intent</button>
      </section>
    </div>`;let i=document.getElementById(`builderIntentPusher`);i?.addEventListener(`change`,()=>ta(t,i.value)),document.getElementById(`builderMigratePusher`)?.addEventListener(`click`,()=>ea(t.uid)),ki(t),xa(`builderIntentType`,e=>{t.intentType=e,I(t),F()});let a=document.getElementById(`builderIntentLocked`);a?.addEventListener(`change`,()=>{t.locked=a.checked,I(t)}),e.querySelectorAll(`[data-join]`).forEach(e=>{e.addEventListener(`change`,()=>{let n=e.dataset.join,r=new Set(t.joins);e.checked?r.add(n):r.delete(n),t.joins=[...r],I(t),F()})}),document.getElementById(`builderDeleteIntent`)?.addEventListener(`click`,()=>Xi(t.uid)),document.getElementById(`builderSaveTemplate`)?.addEventListener(`click`,()=>Ki(t))}function Di(e,t,n){let r=Hn.get(n.type),i=R(n.type),a=r?.fields??[],o=new Set(Bn[n.type]??[]),s=a.filter(e=>o.has(e.path)),c=a.filter(e=>!o.has(e.path)),l=ra(t,n),u=A[z(t.targetPusher)]?.includes(n.type)??!0,d=ji(n.type);e.innerHTML=`
    <div class="builder-inspector-scroll">
      <div class="builder-inspector-head">
        <span class="builder-inspector-icon">${y(r?.icon??`•`)}</span>
        <div>
          <div class="builder-inspector-title">${y(n.name)}</div>
          <div class="builder-inspector-sub">${y(r?.title??n.type)}</div>
        </div>
      </div>
      ${u?``:`<div class="builder-inspector-warning">${y(ri(n,z(t.targetPusher)))}</div>`}
      ${l.length?`<div class="builder-inspector-issues">${l.map(e=>`<div class="builder-inspector-issue ${e.severity}">${y(e.message)}</div>`).join(``)}</div>`:``}
      <section class="builder-inspector-section">
        <h4>Identity</h4>
        <label class="builder-field"><span>Name</span>
          <input id="builderAssetName" class="search-input" value="${y(n.name)}">
          <small>Referenced by name inside this intent.</small>
        </label>
      </section>
      <section class="builder-inspector-section">
        <h4>Connections</h4>
        ${i.length?i.map(e=>{let t=Or(n,e);return`
            <div class="builder-connection">
              <div class="builder-connection-head">
                <span>${y(e.label)}</span>
                <button class="btn-ghost builder-mini" data-connect="${b(e.key)}">+ Connect</button>
              </div>
              <div class="builder-chip-row">
                ${t.map(t=>`<span class="builder-chip">${y(t)} <button data-disconnect="${b(e.key)}" data-ref="${b(t)}">×</button></span>`).join(``)||`<span class="builder-muted">Not connected</span>`}
              </div>
            </div>`}).join(``):`<div class="builder-muted">This asset type has no inbound connections.</div>`}
      </section>
      <section class="builder-inspector-section">
        <h4>Configuration</h4>
        ${s.map(e=>Mi(n,e)).join(``)}
        ${c.length?`<details class="builder-advanced"><summary>Advanced</summary>${c.map(e=>Mi(n,e)).join(``)}</details>`:``}
      </section>
      ${d.length?`
      <section class="builder-inspector-section">
        <h4>Payload</h4>
        ${d.map(e=>`
          <label class="builder-field"><span>${y(e)} path</span>
            <input class="search-input" data-payload="${b(e)}" value="${y(n.payload?.[e]??``)}" placeholder="/partitions/.../payloads/...">
          </label>`).join(``)}
      </section>`:``}
      <section class="builder-inspector-section">
        <h4>Apply order</h4>
        <div class="builder-chip-row">
          ${B(n.dependsOn).map(e=>`<span class="builder-chip">after ${y(String(e))} <button data-remove-dep="${b(String(e))}">×</button></span>`).join(``)||`<span class="builder-muted">Auto-managed by connections</span>`}
        </div>
      </section>
      <section class="builder-inspector-section">
        <label class="builder-field checkbox"><input type="checkbox" id="builderAssetSkip"${n.skip?` checked`:``}> <span>Skip this asset</span></label>
      </section>
      <section class="builder-inspector-section builder-inspector-actions">
        <button class="btn-ghost" id="builderDuplicateAsset">Duplicate</button>
        <button class="btn-ghost builder-danger" id="builderDeleteAsset">Delete</button>
      </section>
    </div>`;let f=document.getElementById(`builderAssetName`);f?.addEventListener(`change`,()=>Bi(t,n,f.value)),f?.addEventListener(`keydown`,e=>{e.key===`Enter`&&f.blur()}),e.querySelectorAll(`[data-connect]`).forEach(e=>{e.addEventListener(`click`,()=>Ca(t.uid,n.name,e.dataset.connect))}),e.querySelectorAll(`[data-disconnect]`).forEach(e=>{e.addEventListener(`click`,()=>bi(t.uid,n.name,e.dataset.disconnect,e.dataset.ref))}),e.querySelectorAll(`[data-remove-dep]`).forEach(e=>{e.addEventListener(`click`,()=>{L(),n.dependsOn=B(n.dependsOn).map(String).filter(t=>t!==e.dataset.removeDep),I(t),F()})}),Ni(t,n,a),Pi(t,n);let p=document.getElementById(`builderAssetSkip`);p?.addEventListener(`change`,()=>{n.skip=p.checked,I(t)}),document.getElementById(`builderDuplicateAsset`)?.addEventListener(`click`,()=>Ri(t.uid,n.name)),document.getElementById(`builderDeleteAsset`)?.addEventListener(`click`,()=>zi(t.uid,n.name))}function Oi(e){let t=z(e.targetPusher),n=[];return t===`aws`?n.push({key:`region`,label:`Region`,placeholder:`eu-west-1`},{key:`account`,label:`Account`,placeholder:`123456789012`}):t===`kubernetes`||t===`docker`?n.push({key:`cluster`,label:`Cluster`,placeholder:`prod`},{key:`namespace`,label:`Namespace`,placeholder:`default`}):n.push({key:`cluster`,label:`Cluster`,placeholder:`local`},{key:`namespace`,label:`Namespace`,placeholder:``},{key:`region`,label:`Region`,placeholder:``},{key:`account`,label:`Account`,placeholder:``}),n.map(t=>`
    <label class="builder-field"><span>${y(t.label)}</span>
      <input class="search-input" data-placement="${t.key}" value="${y(e.target[t.key]??``)}" placeholder="${y(t.placeholder)}">
    </label>`).join(``)}function ki(e){document.querySelectorAll(`[data-placement]`).forEach(t=>{t.addEventListener(`change`,()=>{let n=t.dataset.placement,r=t.value.trim();r?e.target[n]=r:delete e.target[n],I(e)})})}function Ai(e){return z(e.targetPusher)===`aws`?[e.target.account,e.target.region].filter(Boolean).join(` / `):[e.target.cluster,e.target.namespace].filter(Boolean).join(` / `)}function ji(e){return e===`CDKStack`?[`aws`]:e===`K8sResource`?[`k8s`]:[]}function Mi(e,t){let n=ga(e.properties,t.path),r=t.control||`text`,i=`<span>${y(t.title)}</span>`,a=t.description?`<small>${y(t.description)}</small>`:``;if(r===`asset-ref`||r===`asset-refs`)return`
      <div class="builder-field">
        ${i}
        <div class="builder-chip-row">
          ${B(n).map(String).filter(Boolean).map(e=>`<span class="builder-chip">${y(e)}</span>`).join(``)||`<span class="builder-muted">Not connected</span>`}
        </div>
        ${a}
      </div>`;if(r===`boolean`)return`<label class="builder-field checkbox"><input type="checkbox" data-field-path="${b(t.path)}"${n===!0?` checked`:``}> ${i}${a}</label>`;if(r===`select`){let e=n==null?``:String(n);return`
      <label class="builder-field">${i}
        <select class="search-input" data-field-path="${b(t.path)}">
          ${(t.options??[]).map(t=>`<option value="${b(t)}"${e===t?` selected`:``}>${y(t)}</option>`).join(``)}
        </select>${a}
      </label>`}if(r===`json`||r===`list`){let o=`${e.name}:${t.path}`,s;return s=r===`json`?nr.get(o)??(n===void 0?``:JSON.stringify(n,null,2)):B(n).map(String).join(`, `),`<label class="builder-field">${i}${r===`json`?`<textarea class="builder-json" rows="4" data-json-path="${b(t.path)}" data-raw-key="${b(o)}" spellcheck="false">${y(s)}</textarea>`:`<input class="search-input" data-list-path="${b(t.path)}" value="${y(s)}">`}${a}</label>`}return r===`number`?`<label class="builder-field">${i}<input class="search-input" type="number" data-field-path="${b(t.path)}" value="${n==null?``:y(String(n))}">${a}</label>`:r===`textarea`?`<label class="builder-field">${i}<textarea class="builder-json" rows="3" data-field-path="${b(t.path)}">${y(n===void 0?``:String(n))}</textarea>${a}</label>`:`<label class="builder-field">${i}<input class="search-input" data-field-path="${b(t.path)}" value="${n==null?``:y(String(n))}" placeholder="${y(t.placeholder??``)}">${a}</label>`}function Ni(e,t,n){document.querySelectorAll(`[data-field-path]`).forEach(r=>{let i=r.dataset.fieldPath,a=n.find(e=>e.path===i),o=r instanceof HTMLSelectElement||r.type===`checkbox`||a?.control===`textarea`?`change`:`input`;r.addEventListener(o,()=>{let n=t.properties??={},o=r;if(o instanceof HTMLInputElement&&o.type===`checkbox`)_a(n,i,o.checked);else if(a?.control===`number`){let e=Number(o.value);_a(n,i,o.value===``?void 0:Number.isFinite(e)?e:o.value)}else _a(n,i,o.value);I(e)})}),document.querySelectorAll(`[data-json-path]`).forEach(n=>{let r=n.dataset.jsonPath;n.addEventListener(`input`,()=>nr.set(`${t.name}:${r}`,n.value)),n.addEventListener(`blur`,()=>{let i=n.value.trim();if(!i){nr.delete(`${t.name}:${r}`),L(),delete t.properties?.[r],I(e),F();return}try{let n=JSON.parse(i);nr.delete(`${t.name}:${r}`),L(),t.properties=t.properties??{},t.properties[r]=n,I(e),F()}catch{M.onToast(`Invalid JSON for ${r}`,`error`)}})}),document.querySelectorAll(`[data-list-path]`).forEach(n=>{let r=n.dataset.listPath;n.addEventListener(`change`,()=>{let i=n.value.split(`,`).map(e=>e.trim()).filter(Boolean);L(),t.properties=t.properties??{},i.length?t.properties[r]=i:delete t.properties[r],I(e),F()})})}function Pi(e,t){document.querySelectorAll(`[data-payload]`).forEach(n=>{n.addEventListener(`change`,()=>{let r=n.dataset.payload,i=n.value.trim();t.payload=t.payload??{},i?t.payload[r]=i:delete t.payload[r],Object.keys(t.payload).length||delete t.payload,I(e)})})}function Fi(e,t,n=!0){N&&(N.selection={kind:`asset`,intentUid:e,assetName:t},n&&F())}function Ii(e,t=!0){N&&(N.selection.kind===`intent`&&N.selection.intentUid===e||(N.selection={kind:`intent`,intentUid:e},t&&F()))}function Li(e,t,n){let r=N?.intents.find(t=>t.uid===e),i=Hn.get(t);if(!r||!i||!N)return;L();let a=ya(va(i.title),r.assets.map(e=>e.name)),o={type:t,name:a,properties:JSON.parse(JSON.stringify(i.template??{}))};r.assets.push(o),r.positions[a]=n??Tr(r),N.selection={kind:`asset`,intentUid:e,assetName:a},I(r),F();let s=zn[t];s&&M.onToast(s,`info`)}function Ri(e,t){let n=N?.intents.find(t=>t.uid===e),r=n?.assets.find(e=>e.name===t);if(!n||!r||!N)return;L();let i=JSON.parse(JSON.stringify(r));i.name=ya(`${r.name}-copy`,n.assets.map(e=>e.name));let a=n.positions[t]??Tr(n);n.assets.push(i),n.positions[i.name]={x:Math.max(6,a.x+20),y:a.y+30},N.selection={kind:`asset`,intentUid:e,assetName:i.name},I(n),F()}function zi(e,t){let n=N?.intents.find(t=>t.uid===e),r=n?.assets.find(e=>e.name===t);if(!n||!r||!N)return;let i=n.assets.filter(e=>R(e.type).some(n=>Or(e,n).includes(t)));ha(`Delete asset`,i.length?`${t} is used by ${i.map(e=>e.name).join(`, `)}. Deleting it will remove those connections.`:`Delete ${t}?`,`Delete`,!0).then(r=>{if(r){L();for(let e of i)for(let n of R(e.type))Fr(e,n,t);n.assets=n.assets.filter(e=>e.name!==t),delete n.positions[t];for(let e of n.assets)e.dependsOn&&(e.dependsOn=e.dependsOn.filter(e=>e!==t),e.dependsOn.length||delete e.dependsOn);N.selection={kind:`intent`,intentUid:e},I(n),F()}}).catch(M.onError)}function Bi(e,t,n){let r=n.trim();if(r===t.name)return;if(!In.test(r)){M.onToast(`Names must start with a letter and use lowercase letters, digits, and dashes.`,`error`),F();return}if(e.assets.some(e=>e.name===r)){M.onToast(`Asset "${r}" already exists in this intent.`,`error`),F();return}L();let i=t.name;t.name=r;for(let t of e.assets){for(let e of R(t.type)){let n=t.properties??{};if(e.special===`volumeMounts`)for(let e of B(n.volumeMounts))e?.volume===i&&(e.volume=r);else if(e.special===`configMounts`)for(let e of B(n.configMounts))e?.config===i&&(e.config=r);else if(e.many){let t=B(n[e.path]).map(e=>String(e)===i?r:e);t.length&&(n[e.path]=t)}else String(n[e.path]??``)===i&&(n[e.path]=r)}t.dependsOn&&=t.dependsOn.map(e=>e===i?r:e)}if(e.hints?.length){let t=`assets.${i}.`;e.hints=e.hints.map(e=>e?.path?.startsWith(t)?{...e,path:`assets.${r}.`+e.path.slice(t.length)}:e)}let a=e.positions[i];delete e.positions[i],e.positions[r]=a??Tr(e),N&&(N.selection={kind:`asset`,intentUid:e.uid,assetName:r}),I(e),F(),M.onToast(`Renamed ${i} → ${r}`,`success`)}function Vi(e,t,n){let r=N?.intents.find(t=>t.uid===e),i=N?.intents.find(e=>e.uid===t),a=r?.assets.find(e=>e.name===n);if(!r||!i||!a||!N)return;if(i.assets.some(e=>e.name===a.name)){M.onToast(`"${a.name}" already exists in ${i.name}. Rename it first.`,`error`),F();return}L();let o=a.name;r.assets=r.assets.filter(e=>e.name!==o),delete r.positions[o];let s=[];for(let e of r.assets)for(let t of R(e.type))Or(e,t).includes(o)&&(Fr(e,t,o),s.push(e.name));for(let e of R(a.type))for(let t of Or(a,e))i.assets.some(e=>e.name===t)||(Fr(a,e,t),s.push(t));i.assets.push(a),i.positions[o]=Tr(i),N&&(N.selection={kind:`asset`,intentUid:i.uid,assetName:o}),I(r),I(i),F();let c=z(i.targetPusher);A[c]?.includes(a.type)??!0?s.length?M.onToast(`Moved ${o}; removed ${s.length} cross-intent connection${s.length===1?``:`s`}.`,`info`):M.onToast(`Moved ${o} to ${i.name}`,`success`):M.onToast(`Moved ${o} to ${i.name}, but ${a.type} is not supported by ${j[c]??c} pushers.`,`error`)}function Hi(){if(!N)return;L();let e=ya(`intent`,N.intents.map(e=>e.name)),t=N.partition.spec.defaults?.targetPusher||N.intents[0]?.targetPusher||Un[0]?.name||``,n={uid:e,name:e,isNew:!0,dirty:!0,expectedVersionID:``,intentType:`standard`,targetPusher:t,target:Qi(t),joins:[],locked:!1,hints:[],assets:[],positions:{}};N.intents.push(n),N.selection={kind:`intent`,intentUid:n.uid},I(n),F()}function Ui(){try{let e=localStorage.getItem(Rn);if(!e){P=[];return}let t=JSON.parse(e),n=Array.isArray(t)?t:t?.templates;P=Array.isArray(n)?n.filter(e=>e?.id&&e?.name&&Array.isArray(e?.assets)):[]}catch{P=[]}}function Wi(){try{localStorage.setItem(Rn,JSON.stringify({templates:P}))}catch{}}function Gi(){return`tpl-${Date.now().toString(36)}-${Math.random().toString(36).slice(2,7)}`}async function Ki(e){if(!e.assets.length){M.onToast(`Add at least one asset before saving a template.`,`error`);return}let t=await ma({title:`Save "${e.name}" as template`,description:`Captures assets, connections, and settings so you can drop it into any partition.`,fields:[{name:`name`,label:`Template name`,type:`text`,value:e.name},{name:`description`,label:`Description`,type:`text`,value:``}],actions:[{key:`cancel`,label:`Cancel`},{key:`ok`,label:`Save template`,primary:!0}]});if(!t||t.action!==`ok`)return;let n=String(t.values.name??``).trim()||e.name,r={id:Gi(),name:n,description:String(t.values.description??``).trim(),savedAt:Date.now(),intentType:e.intentType,targetPusher:e.targetPusher,target:JSON.parse(JSON.stringify(e.target??{})),locked:e.locked,hints:JSON.parse(JSON.stringify(e.hints??[])),assets:JSON.parse(JSON.stringify(e.assets)),sourceIntent:e.name};P.unshift(r),Wi(),F(),M.onToast(`Template "${n}" saved`,`success`)}function qi(e){let t=P.find(t=>t.id===e);t&&ha(`Delete template`,`Delete template "${t.name}"?`,`Delete`,!0).then(n=>{n&&(P=P.filter(t=>t.id!==e),Wi(),F(),M.onToast(`Template "${t.name}" deleted`,`success`))}).catch(M.onError)}function Ji(e){let t=P.find(t=>t.id===e);if(!t||(N||lr(),!N))return;L();let n=ya(va(t.name),N.intents.map(e=>e.name)),r=t.targetPusher||N.partition.spec.defaults?.targetPusher||N.intents[0]?.targetPusher||Un[0]?.name||``,i=Object.keys(t.target??{}).length?JSON.parse(JSON.stringify(t.target)):Qi(r),a=JSON.parse(JSON.stringify(t.assets));t.sourceIntent&&t.sourceIntent!==n&&(a=a.map(e=>e.properties?{...e,properties:jr(e.properties,t.sourceIntent,n)}:e));let o={uid:n,name:n,isNew:!0,dirty:!0,expectedVersionID:``,intentType:t.intentType||`standard`,targetPusher:r,target:i,joins:[],locked:!1,hints:JSON.parse(JSON.stringify(t.hints??[])),assets:a,positions:{}};Cr(o),N.intents.push(o),N.selection={kind:`intent`,intentUid:o.uid},I(o),F(),M.onToast(`Intent "${n}" added from template "${t.name}"`,`success`)}function Yi(e,t){let n=N?.intents.find(t=>t.uid===e),r=t.trim();if(!n||r===n.name)return;if(!In.test(r)){M.onToast(`Intent names must start with a letter and use lowercase letters, digits, and dashes.`,`error`),F();return}if(N.intents.some(t=>t.uid!==e&&t.name===r)){M.onToast(`Intent "${r}" already exists.`,`error`),F();return}L();let i=n.name;n.name=r;for(let e of N.intents){e.joins=e.joins.map(e=>e===i?r:e);for(let t of e.assets)t.properties&&=jr(t.properties,i,r)}I(n),F()}function Xi(e){let t=N?.intents.find(t=>t.uid===e);!t||!N||ha(`Delete intent`,`Delete "${t.name}" and its ${t.assets.length} asset${t.assets.length===1?``:`s`}?`,`Delete`,!0).then(n=>{if(n){L(),N.intents=N.intents.filter(t=>t.uid!==e);for(let e of N.intents)e.joins=e.joins.filter(e=>e!==t.name);N.selection=N.intents.length?{kind:`intent`,intentUid:N.intents[0].uid}:{kind:`partition`},I(t),F()}}).catch(M.onError)}function z(e){let t=String(e??``).toLowerCase();return t.includes(`aws`)?`aws`:t.includes(`gcp`)||t.includes(`google`)?`gcp`:t.includes(`k8s`)||t.includes(`kubernetes`)?`kubernetes`:t.includes(`docker`)?`docker`:t.includes(`local`)?`local`:`other`}function Zi(e){let t=new Set(Un.map(e=>e.name));e&&t.add(e);let n=[...t].sort((e,t)=>e.localeCompare(t));return`<option value=""${e?``:` selected`}>— select a pusher —</option>`+n.map(t=>{let n=Un.find(e=>e.name===t)?.kind??z(t);return`<option value="${b(t)}"${e===t?` selected`:``}>${y(t)} · ${y(j[n]??n)}</option>`}).join(``)}function Qi(e){let t=z(e),n=Un.find(t=>t.name===e);return t===`aws`||t===`gcp`?{account:n?.account??``,region:n?.region??``}:t===`kubernetes`||t===`docker`?{cluster:$i(e),namespace:``}:t===`local`?{cluster:`local`}:{}}function $i(e){let t=/^(?:k8s|kubernetes|docker|local)[-_:](.+)$/i.exec(e);return t?t[1]:``}async function ea(e){let t=N?.intents.find(t=>t.uid===e);if(!t)return;let n=Un.map(e=>({value:e.name,label:`${e.name} · ${j[e.kind]??e.kind}${e.account?` · ${e.account}`:``}${e.region?` · ${e.region}`:``}${e.description?` · ${e.description}`:``}`}));if(!n.length){M.onToast(`No pushers registered. Add one under Pushers & Repos.`,`error`);return}let r=await ma({title:`Assign "${t.name}" to a pusher`,description:`Assets move with the intent. Placement defaults are filled from the pusher.`,fields:[{name:`pusher`,label:`Pusher`,type:`select`,options:n,value:t.targetPusher}],actions:[{key:`cancel`,label:`Cancel`},{key:`ok`,label:`Assign`,primary:!0}]});!r||r.action!==`ok`||ta(t,String(r.values.pusher??``))}async function ta(e,t){if(!N||!t||t===e.targetPusher)return;let n=z(t),r=Un.find(e=>e.name===t),i={...e.target};n===`aws`?(i.account=i.account||r?.account||``,i.region=i.region||r?.region||``,delete i.cluster):n===`kubernetes`||n===`docker`?(i.cluster=i.cluster||$i(t),delete i.region,delete i.account):n===`local`&&(i.cluster=i.cluster||`local`,delete i.region,delete i.account);let a=e.assets.filter(e=>!(A[n]?.includes(e.type)??!0)),o=!1;if(a.length){let e=await ma({title:`Move to ${j[n]??n}?`,description:`${a.length} asset${a.length===1?` is`:`s are`} not supported by "${t}". You can keep them (they will fail at apply) or remove them now.`,fields:[{name:`remove`,label:`Remove unsupported assets (${a.map(e=>e.name).join(`, `)})`,type:`checkbox`,value:!1}],actions:[{key:`cancel`,label:`Cancel`},{key:`ok`,label:`Move intent`,primary:!0}]});if(!e||e.action!==`ok`){F();return}o=e.values.remove===!0}if(L(),o){let t=new Set(a.map(e=>e.name));e.assets=e.assets.filter(e=>!t.has(e.name));for(let n of t)delete e.positions[n]}e.targetPusher=t,e.target=i,e.dirty=!0,I(e),F(),M.onToast(`"${e.name}" assigned to ${t}`,`success`)}function na(e,t,n){let r=e.assets.find(e=>e.name===n);return!!r&&Nr(t,r.type)}function ra(e,t){let n=[],r=t.properties??{},i=(r,i)=>{r||n.push({severity:`error`,message:i,intentUid:e.uid,asset:t.name,source:`client`})};switch(t.type){case`Compute`:i(V(r.image),`Image is required.`),e.assets.filter(e=>e.type===`Observability`&&B(e.properties?.targets).includes(t.name)).length>1&&n.push({severity:`error`,message:`Multiple Observability assets target ${t.name}; only one sidecar per compute is supported.`,intentUid:e.uid,asset:t.name,source:`client`});break;case`Database`:case`SQLDatabase`:i(V(r.engine),`Engine is required.`);break;case`ObjectStore`:i(V(r.engine),`Engine is required.`);break;case`Observability`:i(V(r.config)||V(r.endpoint)||B(r.exporters).length>0,`Set a config, endpoint, or exporter.`),z(e.targetPusher)===`aws`&&!B(r.targets).length&&n.push({severity:`warning`,message:`AWS observability runs as a sidecar; connect at least one Compute target.`,intentUid:e.uid,asset:t.name,source:`client`});break;case`TraefikRoute`:i(V(r.hostname),`Hostname is required.`),i(V(r.target),`Connect a Compute target.`);break;case`Secret`:{let a=V(r.value),o=V(r.secretRef);a&&o?n.push({severity:`error`,message:`Set either value or secretRef, not both.`,intentUid:e.uid,asset:t.name,source:`client`}):i(a||o,`Set value or secretRef.`);break}case`ImageBuild`:i(V(r.repository),`Repository is required.`),i(V(r.buildContext)||V(r.sourceImage),`Set buildContext or sourceImage.`),V(r.buildContext)&&i(V(r.dockerfile),`Dockerfile is required with buildContext.`);break;case`CDKStack`:i(V(t.payload?.aws),`payload.aws path is required.`);break;case`K8sResource`:i(V(t.payload?.k8s)||V(t.payload?.kubernetes),`payload.k8s path is required.`);break;case`Config`:i(V(r.content)||Object.keys(r.data??{}).length>0||Object.keys(t.payload??{}).length>0,`Set content, data, or payload.`);break;case`LoadBalancer`:i(B(r.targets).length>0||V(r.existingName),`Connect at least one Compute target.`),i(B(r.listeners).length>0,`Add at least one listener.`);break}for(let r of R(t.type))for(let i of Or(t,r)){let a=e.assets.find(e=>e.name===i);a?Nr(r,a.type)||n.push({severity:`error`,message:`${r.label} must reference a ${Mr(r)}, not ${a.type}.`,intentUid:e.uid,asset:t.name,source:`client`}):n.push({severity:`error`,message:`${r.label} references unknown asset "${i}".`,intentUid:e.uid,asset:t.name,source:`client`})}return n}function ia(e){let t=A[z(e.targetPusher)]??A.other;return e.assets.filter(e=>!t.includes(e.type))}function aa(e){return ia(e).length}function oa(){let e=[];if(!N)return e;let t=N.partition.metadata.name??``;t?In.test(t)||e.push({severity:`error`,message:`Partition name must start with a letter and use lowercase letters, digits, and dashes.`,source:`client`}):e.push({severity:`error`,message:`Partition name is required.`,source:`client`}),N.intents.length||e.push({severity:`error`,message:`Add at least one intent.`,source:`client`});let n=new Set;for(let t of N.intents){In.test(t.name)||e.push({severity:`error`,message:`Intent name "${t.name}" must start with a letter and use lowercase letters, digits, and dashes.`,source:`client`}),n.has(t.name)&&e.push({severity:`error`,message:`Duplicate intent "${t.name}".`,source:`client`}),n.add(t.name),t.targetPusher||e.push({severity:`error`,message:`Assign a target pusher.`,intentUid:t.uid,intent:t.name,source:`client`});let r=z(t.targetPusher);r===`aws`?(V(t.target.region)||e.push({severity:`error`,message:`AWS placement needs a region.`,intentUid:t.uid,intent:t.name,source:`client`}),V(t.target.account)||e.push({severity:`error`,message:`AWS placement needs an account.`,intentUid:t.uid,intent:t.name,source:`client`})):r===`kubernetes`||r===`docker`?V(t.target.cluster)||e.push({severity:`error`,message:`${j[r]} placement needs a cluster.`,intentUid:t.uid,intent:t.name,source:`client`}):!V(t.target.cluster)&&!V(t.target.namespace)&&!V(t.target.region)&&!V(t.target.account)&&e.push({severity:`error`,message:`Set a target placement.`,intentUid:t.uid,intent:t.name,source:`client`}),t.intentType===`observed`&&r!==`aws`&&e.push({severity:`error`,message:`Observed intents require an AWS pusher.`,intentUid:t.uid,intent:t.name,source:`client`});for(let n of t.joins)N.intents.some(e=>e.name===n)||e.push({severity:`error`,message:`Waits for unknown intent "${n}".`,intentUid:t.uid,intent:t.name,source:`client`});let i=new Set;for(let n of t.assets)In.test(n.name)||e.push({severity:`error`,message:`Asset name "${n.name}" is invalid.`,intentUid:t.uid,intent:t.name,asset:n.name,source:`client`}),i.has(n.name)&&e.push({severity:`error`,message:`Duplicate asset "${n.name}".`,intentUid:t.uid,intent:t.name,asset:n.name,source:`client`}),i.add(n.name),e.push(...ra(t,n)),(A[r]??A.other).includes(n.type)||e.push({severity:`warning`,message:`${n.type} is not supported by ${j[r]??r} pushers.`,intentUid:t.uid,intent:t.name,asset:n.name,source:`client`})}return sa(N.intents)&&e.push({severity:`error`,message:`Intent apply order contains a cycle.`,source:`client`}),e}function sa(e){let t=new Map(e.map(e=>[e.name,e])),n=new Set,r=new Set,i=e=>{if(r.has(e))return!1;if(n.has(e))return!0;n.add(e);let a=t.get(e);for(let e of a?.joins??[])if(i(e))return!0;return n.delete(e),r.add(e),!1};return e.some(e=>i(e.name))}function ca(){return[...oa(),...qn]}function la(){Jn!==void 0&&window.clearTimeout(Jn),Jn=window.setTimeout(()=>{ua().catch(()=>{})},900)}async function ua(){if(!N)return;let e=N.partition.metadata.name||N.editingPartition;if(!e||!In.test(e))return;let t=gr();qn=((await v(`/api/partitions/${encodeURIComponent(e)}/validate`,{method:`POST`,headers:{"Content-Type":`application/json`},body:JSON.stringify(t)}))?.errors??[]).map(e=>({severity:`error`,message:e.message,intent:e.intent,asset:e.asset,source:`server`})),da()}function da(){let e=document.getElementById(`builderProblems`);if(!e||!N)return;let t=ca();if(!t.length){e.classList.add(`hidden`),e.innerHTML=``;return}let n=t.filter(e=>e.severity===`error`).length,r=t.length-n;e.classList.remove(`hidden`),e.innerHTML=`
    <div class="builder-problems-head">
      <b>${n?`${n} problem${n===1?``:`s`}`:``}${n&&r?` · `:``}${r?`${r} warning${r===1?``:`s`}`:``}</b>
      <button class="builder-problems-close" id="builderProblemsClose" aria-label="Hide problems">×</button>
    </div>
    <div class="builder-problems-list">
      ${t.map((e,t)=>`
        <button class="builder-problem ${e.severity} ${e.source}" data-problem-index="${t}">
          <span class="builder-problem-dot"></span>
          <span class="builder-problem-text">${e.intent?`<b>${y(e.intent)}</b>${e.asset?` / ${y(e.asset)}`:``} — `:``}${y(e.message)}</span>
        </button>`).join(``)}
    </div>`,document.getElementById(`builderProblemsClose`)?.addEventListener(`click`,()=>e.classList.add(`hidden`)),e.querySelectorAll(`[data-problem-index]`).forEach(e=>{e.addEventListener(`click`,()=>fa(t[Number(e.dataset.problemIndex)]))})}function fa(e){if(N){if(e.intent){let t=N.intents.find(t=>t.name===e.intent);t&&(e.asset?N.selection={kind:`asset`,intentUid:t.uid,assetName:e.asset}:N.selection={kind:`intent`,intentUid:t.uid})}else N.selection={kind:`partition`};if(F(),e.asset){let t=document.querySelector(`.builder-node[data-asset="${ba(e.asset)}"]`);t?.classList.add(`attention`),setTimeout(()=>t?.classList.remove(`attention`),1600)}}}async function pa(){if(!N)return;let e=oa().filter(e=>e.severity===`error`);if(e.length){M.onToast(`Fix ${e.length} problem${e.length===1?``:`s`} before saving.`,`error`),fa(e[0]);return}let t=N.partition.metadata.name.trim();if(!t){M.onToast(`Partition name is required.`,`error`);return}let n=document.getElementById(`builderSave`);n&&(n.disabled=!0);try{let e=gr(),n=await v(`/api/partitions/${encodeURIComponent(t)}/bundle`,{method:`PUT`,headers:{"Content-Type":`application/json`},body:JSON.stringify(e)});N.partitionVersionID=n?.partitionVersionID??N.partitionVersionID;let r=n?.intentVersionIDs??{};for(let e of N.intents)r[e.name]&&(e.expectedVersionID=r[e.name]),e.dirty=!1,e.isNew=!1;N.isNew=!1,N.dirty=!1,N.editingPartition=t;let i=n?.removedIntents??[];try{localStorage.removeItem(Ln+t),localStorage.removeItem(Ln+`__new__`)}catch{}$n=!1,qn=[],M.onOpenPartition(t),F(),M.onToast(`Saved ${N.intents.length} intent${N.intents.length===1?``:`s`}${i.length?`, removed ${i.length}`:``}`,`success`)}catch(e){M.onToast(e?.message??`Save failed`,`error`),qn=[{severity:`error`,message:e?.message??`Save failed`,source:`server`}],da()}finally{n&&(n.disabled=!1)}}function ma(e){return new Promise(t=>{let n=document.createElement(`div`);n.className=`builder-modal-overlay`;let r=(e.fields??[]).map(e=>e.type===`select`?`
          <label class="builder-field"><span>${y(e.label)}</span>
            <select class="search-input" data-modal-field="${b(e.name)}">
              ${(e.options??[]).map(t=>`<option value="${b(t.value)}"${e.value===t.value?` selected`:``}>${y(t.label)}</option>`).join(``)}
            </select>
            ${e.description?`<small>${y(e.description)}</small>`:``}
          </label>`:e.type===`checkbox`?`<label class="builder-field checkbox"><input type="checkbox" data-modal-field="${b(e.name)}"${e.value===!0||e.value===`true`?` checked`:``}> <span>${y(e.label)}</span></label>`:`<label class="builder-field"><span>${y(e.label)}</span><input class="search-input" data-modal-field="${b(e.name)}" value="${y(String(e.value??``))}"></label>`).join(``);n.innerHTML=`
      <div class="builder-modal" role="dialog" aria-modal="true">
        <h3>${y(e.title)}</h3>
        ${e.description?`<p>${y(e.description)}</p>`:``}
        ${e.bodyHtml??``}
        ${r}
        <div class="builder-modal-actions">
          ${e.actions.map(e=>`<button class="btn-${e.primary?`primary`:e.danger?`danger`:`ghost`}" data-modal-action="${b(e.key)}">${y(e.label)}</button>`).join(``)}
        </div>
      </div>`;let i=e=>{n.remove(),document.removeEventListener(`keydown`,o),t(e)},a=()=>{let e={};return n.querySelectorAll(`[data-modal-field]`).forEach(t=>{let n=t.dataset.modalField;t instanceof HTMLInputElement&&t.type===`checkbox`?e[n]=t.checked:e[n]=t.value}),e},o=e=>{e.key===`Escape`&&i(null)};n.querySelectorAll(`[data-modal-action]`).forEach(e=>{e.addEventListener(`click`,()=>i({action:e.dataset.modalAction,values:a()}))}),n.addEventListener(`click`,e=>{e.target===n&&i(null)}),document.addEventListener(`keydown`,o),document.body.appendChild(n),n.querySelector(`[data-modal-field]`)?.focus()})}async function ha(e,t,n,r){return(await ma({title:e,description:t,actions:[{key:`cancel`,label:`Cancel`},{key:`ok`,label:n,primary:!r,danger:r}]}))?.action===`ok`}function B(e){return Array.isArray(e)?e:e==null||e===``?[]:[e]}function ga(e,t){return t.split(`.`).reduce((e,t)=>e?.[t],e)}function _a(e,t,n){let r=t.split(`.`),i=e;for(let e=0;e<r.length-1;e++)(typeof i[r[e]]!=`object`||i[r[e]]===null)&&(i[r[e]]={}),i=i[r[e]];n===void 0?delete i[r[r.length-1]]:i[r[r.length-1]]=n}function V(e){return e==null?``:String(e).trim()}function va(e){return e.toLowerCase().replace(/[^a-z0-9]+/g,`-`).replace(/^-+|-+$/g,``).replace(/^[^a-z]+/,``)||`asset`}function ya(e,t){let n=e,r=2;for(;t.includes(n);)n=`${e}-${r++}`;return n}function ba(e){return e.replace(/["\\]/g,`\\$&`)}function xa(e,t){let n=document.getElementById(e);n&&n.addEventListener(`change`,()=>{t(n.value),_r(),Ur(),la()})}function Sa(){document.getElementById(`builderSave`)?.addEventListener(`click`,()=>pa().catch(M.onError)),document.getElementById(`builderOpenConnections`)?.addEventListener(`click`,()=>M.onOpenConnections()),document.getElementById(`builderInspector`)?.addEventListener(`click`,e=>{e.target.closest(`#builderOpenConnections`)&&M.onOpenConnections()}),document.getElementById(`builderAutoLayout`)?.addEventListener(`click`,()=>Dr()),document.getElementById(`builderDiscard`)?.addEventListener(`click`,()=>br()),document.getElementById(`builderRestoreDraft`)?.addEventListener(`click`,()=>yr()),document.getElementById(`builderPaletteSearch`)?.addEventListener(`input`,()=>Qr()),document.getElementById(`builderPartitionLabel`)?.addEventListener(`click`,()=>{N&&(N.selection={kind:`partition`},F())}),document.getElementById(`builderPanel`)?.addEventListener(`keydown`,e=>{let t=e,n=t.metaKey||t.ctrlKey;n&&t.key.toLowerCase()===`z`?(t.preventDefault(),t.shiftKey?Sr():xr()):n&&t.key.toLowerCase()===`s`?(t.preventDefault(),pa().catch(M.onError)):t.key===`Escape`&&(tr||er)&&(tr=null,er=null,gi(),F())})}function Ca(e,t,n){let r=N?.intents.find(t=>t.uid===e),i=r?.assets.find(e=>e.name===t),a=i?R(i.type).find(e=>e.key===n):void 0;!r||!i||!a||(tr={intentUid:e,assetName:t,connector:a},M.onToast(`Click a ${Mr(a)} to connect (Esc to cancel)`,`info`),hi(e,t,a))}var H=null,wa=``,Ta=``,Ea=!1,Da=()=>{},Oa=null,ka=new Set;function Aa(e){Da=e,document.getElementById(`runbooksRefresh`)?.addEventListener(`click`,()=>{Ma(!0).catch(Da)}),document.getElementById(`runbookSearch`)?.addEventListener(`input`,e=>{Ta=e.target.value.trim().toLowerCase(),Na()}),document.getElementById(`runbookList`)?.addEventListener(`click`,e=>{let t=e.target.closest(`[data-runbook-select]`);t&&(wa=t.dataset.runbookSelect??``,Na())}),document.getElementById(`runbookDetail`)?.addEventListener(`submit`,e=>{e.preventDefault(),za().catch(Da)}),document.getElementById(`runbookRuns`)?.addEventListener(`click`,e=>{let t=e.target.closest(`[data-runbook-approve]`);if(t){Va(t.dataset.runbookApprove??``).catch(Da);return}let n=e.target.closest(`[data-runbook-deny]`);if(n){Ba(n.dataset.runbookDeny??``,`deny`).catch(Da);return}let r=e.target.closest(`[data-runbook-cancel]`);if(r){Ba(r.dataset.runbookCancel??``,`cancel`).catch(Da);return}let i=e.target.closest(`[data-runbook-expand]`);if(!i)return;let a=i.dataset.runbookExpand??``;ka.has(a)?ka.delete(a):ka.add(a),Ia()}),Oa===null&&(Oa=window.setInterval(()=>{let e=document.getElementById(`runbooksPanel`);e&&!e.classList.contains(`hidden`)&&!Ea&&Ma(!1).catch(()=>void 0)},15e3))}async function ja(e=!1){let t=document.getElementById(`runbooksPanel`);if(!(!t||t.classList.contains(`hidden`))){if(!H||e){await Ma(e);return}Na()}}async function Ma(e){if(!Ea){Ea=!0;try{let e=await v(`/api/runbooks`);H=e,(!wa||!e.runbooks.some(e=>e.id===wa))&&(wa=e.runbooks[0]?.id??``),Na()}catch(t){throw e&&C(`Unable to load runbooks: ${t.message}`,`error`),t}finally{Ea=!1}}}function Na(){if(!H)return;Pa(),Fa(),Ia();let e=document.getElementById(`runbooksSummary`);if(e){let t=H.runs.filter(e=>e.state===`awaiting_approval`).length;e.textContent=`${H.runbooks.length} runbooks · ${H.runs.length} recent runs${t?` · ${t} awaiting approval`:``}`}}function Pa(){let e=document.getElementById(`runbookList`);if(!e||!H)return;let t=H.runbooks.filter(e=>Ta?`${e.id} ${e.name} ${e.partition??``}`.toLowerCase().includes(Ta):!0);if(t.length===0){e.innerHTML=`<p class="muted text-[13px] px-1 py-2">No runbooks${Ta?` match the search`:` yet`}. Add YAML under <code>/.runbooks/</code>.</p>`;return}e.innerHTML=t.map(e=>{let t=e.id===wa,n=e.partition?`<span class="pill">${y(e.partition)}</span>`:`<span class="pill">all partitions</span>`,r=H.runs.filter(t=>t.runbookId===e.id).length;return`
      <button type="button" data-runbook-select="${b(e.id)}"
        class="w-full text-left rounded-md border px-3 py-2 transition ${t?`border-primary bg-primary/5`:`border-border hover:border-primary/60`}">
        <div class="flex items-center justify-between gap-2">
          <span class="font-semibold text-text-primary text-[13px]">${y(e.name)}</span>
          <span class="text-[12px] text-text-muted">${e.steps.length} steps</span>
        </div>
        <div class="flex items-center gap-1.5 mt-1.5 flex-wrap">
          ${n}
          <span class="pill">${r} runs</span>
        </div>
        ${e.description?`<p class="text-[12px] text-text-secondary mt-1.5">${y(e.description)}</p>`:``}
      </button>`}).join(``)}function Fa(){let e=document.getElementById(`runbookDetail`);if(!e||!H)return;let t=H.runbooks.find(e=>e.id===wa);if(!t){e.innerHTML=`<p class="muted text-[13px]">Select a runbook.</p>`;return}let n=t.parameters??[],r=n.length===0?`<p class="muted text-[12.5px]">This runbook has no parameters.</p>`:n.map(e=>{let t=e.required?`<span class="text-critical"> *</span>`:``,n=e.default??``;if(e.type===`enum`){let r=(e.values??[]).map(e=>`<option value="${b(e)}"${e===n?` selected`:``}>${y(e)}</option>`).join(``);return`<label class="grid gap-1 text-[12px] text-text-secondary">${y(e.name)}${t}
          <select class="search-input" data-runbook-param="${b(e.name)}">${r}</select></label>`}return e.type===`bool`?`<label class="grid gap-1 text-[12px] text-text-secondary">${y(e.name)}${t}
          <select class="search-input" data-runbook-param="${b(e.name)}">
            <option value="false"${n===`false`?` selected`:``}>false</option>
            <option value="true"${n===`true`?` selected`:``}>true</option>
          </select></label>`:`<label class="grid gap-1 text-[12px] text-text-secondary">${y(e.name)}${t}
        <input class="search-input" data-runbook-param="${b(e.name)}" value="${b(n)}"
          ${e.type===`int`?`inputmode="numeric"`:``} placeholder="${b(e.name)}"></label>`}).join(``),i=t.steps.map((e,t)=>`
    <li class="flex items-center gap-2 text-[12px]">
      <span class="text-text-muted w-5 text-right">${t+1}</span>
      <span class="font-mono text-text-secondary">${y(e.action)}</span>
      <span class="text-text-muted">${y(e.id)}</span>
    </li>`).join(``);e.innerHTML=`
    <div class="flex items-start justify-between gap-3">
      <div>
        <h3 class="text-[15px] font-semibold text-text-primary">${y(t.name)}</h3>
        <p class="text-[12px] text-text-muted font-mono">${y(t.id)}</p>
      </div>
      <span class="pill">${t.partition?y(t.partition):`global`}</span>
    </div>
    ${t.description?`<p class="text-[12.5px] text-text-secondary mt-2">${y(t.description)}</p>`:``}
    <details class="mt-3">
      <summary class="text-[12px] text-text-secondary cursor-pointer">Steps (${t.steps.length})</summary>
      <ol class="mt-2 grid gap-1">${i}</ol>
    </details>
    <form id="runbookRunForm" class="grid gap-3 mt-4">
      ${r}
      <button class="btn-primary justify-self-start" type="submit">Run</button>
    </form>`}function Ia(){let e=document.getElementById(`runbookRuns`);if(!e||!H)return;let t=H.runs.filter(e=>!Ta||`${e.id} ${e.runbookId} ${e.state}`.toLowerCase().includes(Ta));if(t.length===0){e.innerHTML=`<p class="muted text-[13px] px-1 py-2">No runs recorded yet.</p>`;return}e.innerHTML=`<div class="divide-y divide-border">${t.map(e=>{let t=ka.has(e.id),n=e.state===`awaiting_approval`?`<button class="btn-ghost" type="button" data-runbook-approve="${b(e.id)}">Approve</button>
         <button class="btn-ghost" type="button" data-runbook-deny="${b(e.id)}">Deny</button>`:``,r=[`queued`,`running`,`awaiting_approval`].includes(e.state)?`<button class="btn-ghost" type="button" data-runbook-cancel="${b(e.id)}">Cancel</button>`:``;return`<div class="py-2">
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
        <button type="button" data-runbook-expand="${b(e.id)}"
          class="font-mono text-[12px] text-text-secondary hover:text-text-primary" aria-expanded="${t}">
          ${t?`▾`:`▸`} ${y(e.id)}
        </button>
        <span class="text-text-primary">${y(e.runbookId)}</span>
        ${e.partition?`<span class="pill">${y(e.partition)}</span>`:``}
        ${Ra(e.state)}
        <span class="text-[12px] text-text-muted">${y(S(e.createdAt))}</span>
        ${e.approvedBy?`<span class="text-[12px] text-text-muted">approved by ${y(e.approvedBy)}</span>`:``}
        <span class="ml-auto flex items-center gap-1.5">${n}${r}</span>
      </div>
      ${t?La(e):``}
    </div>`}).join(``)}</div>`}function La(e){let t=e.results??[];return t.length===0?`<p class="text-[12px] text-text-muted mt-2 ml-5">No steps have run yet.</p>`:`<ol class="mt-2 ml-5 grid gap-1.5">${t.map(e=>`
    <li class="flex items-start gap-2 text-[12px]">
      <span class="mt-1 inline-block w-1.5 h-1.5 rounded-full ${e.state===`succeeded`?`bg-healthy`:e.state===`failed`?`bg-critical`:`bg-warning`}"></span>
      <span class="font-mono text-text-secondary min-w-[90px]">${y(e.stepId)}</span>
      <span class="text-text-muted">${y(e.state)}${e.attempts&&e.attempts>1?` · ${e.attempts} attempts`:``}</span>
      ${e.output?`<span class="text-text-secondary">${y(e.output)}</span>`:``}
      ${e.error?`<span class="text-critical">${y(e.error)}</span>`:``}
    </li>`).join(``)}</ol>
    ${e.parameters&&Object.keys(e.parameters).length?`<div class="mt-2 ml-5 text-[12px] text-text-muted">parameters: ${Object.entries(e.parameters).map(([e,t])=>`${y(e)}=${y(t)}`).join(` · `)}</div>`:``}`}function Ra(e){return`<span class="badge ${e===`succeeded`?`badge-healthy`:e===`failed`||e===`timed_out`?`badge-failing`:e===`awaiting_approval`?`badge-attention`:e===`cancelled`?`badge-neutral`:`badge-pending`}">${y(x(e))}</span>`}async function za(){let e=H?.runbooks.find(e=>e.id===wa);if(!e)return;let t={};document.querySelectorAll(`[data-runbook-param]`).forEach(e=>{t[e.dataset.runbookParam??``]=e.value}),C(`Queued ${(await v(`/api/runbooks/${encodeURIComponent(e.id)}/run`,{method:`POST`,headers:{"Content-Type":`application/json`},body:JSON.stringify({parameters:t})})).runId}`,`success`),await Ma(!0)}async function Ba(e,t){e&&(await v(`/api/runbooks/runs/${encodeURIComponent(e)}/${t}`,{method:`POST`,headers:{"Content-Type":`application/json`},body:JSON.stringify({})}),C(`Run ${e} ${t===`deny`?`denied`:`cancelled`}`,`success`),await Ma(!0))}async function Va(e){e&&(await v(`/api/runbooks/runs/${encodeURIComponent(e)}/approve`,{method:`POST`,headers:{"Content-Type":`application/json`},body:JSON.stringify({})}),C(`Approval queued for ${e}`,`success`),await Ma(!0))}var Ha=null,U=null,Ua=``,Wa=!1,Ga=()=>{};function Ka(e){Ga=e,document.getElementById(`supplyChainRefresh`)?.addEventListener(`click`,()=>{Ja(!0).catch(Ga)}),document.getElementById(`supplyChainLookup`)?.addEventListener(`submit`,e=>{e.preventDefault(),Ya().catch(Ga)}),document.getElementById(`supplyChainWaiverForm`)?.addEventListener(`submit`,e=>{e.preventDefault(),Xa().catch(Ga)})}async function qa(e=!1){let t=document.getElementById(`supplyChainPanel`);if(!(!t||t.classList.contains(`hidden`))){if(!Ha||e){await Ja(e);return}Za()}}async function Ja(e){if(!Wa){Wa=!0;try{Ha=await v(`/api/supplychain/policy`),Za()}catch(t){throw e&&C(`Unable to load supply-chain policy: ${t.message}`,`error`),t}finally{Wa=!1}}}async function Ya(){let e=document.getElementById(`supplyChainTenant`)?.value.trim()||`default`,t=document.getElementById(`supplyChainRepo`)?.value.trim()||``,n=document.getElementById(`supplyChainDigest`)?.value.trim()||``;if(U=null,Ua=``,!t||!n){Ua=`Repository and digest are required.`,$a();return}try{U=await v(`/api/supplychain/attestations?tenant=${encodeURIComponent(e)}&repo=${encodeURIComponent(t)}&digest=${encodeURIComponent(n)}`)}catch(e){Ua=e.message}$a()}async function Xa(){let e=e=>document.getElementById(e)?.value.trim()||``,t={cve:e(`supplyChainWaiverCve`),reason:e(`supplyChainWaiverReason`),expires:e(`supplyChainWaiverExpires`),approvedBy:e(`supplyChainWaiverApprover`)};if(!t.cve||!t.reason||!t.approvedBy){C(`CVE, reason, and approver are required`,`error`);return}await v(`/api/supplychain/waivers`,{method:`POST`,headers:{"Content-Type":`application/json`},body:JSON.stringify(t)}),C(`Waiver ${t.cve} saved`,`success`),await Ja(!0)}function Za(){Qa(),$a()}function Qa(){let e=document.getElementById(`supplyChainPolicySummary`),t=document.getElementById(`supplyChainWaivers`);if(!Ha){e&&(e.textContent=`Loading policy…`);return}let n=Ha.mode===`enforce`?`badge-failing`:Ha.mode===`warn`?`badge-attention`:`badge-neutral`,r=Ha.require??{};if(e&&(e.innerHTML=`
      <div class="flex flex-wrap items-center gap-2">
        <span class="badge ${n}">${y(x(Ha.mode||`report`))}</span>
        <span class="pill">max severity ${y(Ha.vulnerabilities?.maxSeverity||`high`)}</span>
        <span class="pill">SBOM ${r.sbom?`required`:`optional`}</span>
        <span class="pill">signature ${r.signature?`required`:`optional`}</span>
        <span class="pill">provenance ${r.provenance?`required`:`optional`}</span>
        ${Ha.secrets?.blockOnFind?`<span class="pill">secrets block</span>`:``}
      </div>`),!t)return;let i=Ha.vulnerabilities?.allow??[];if(i.length===0){t.innerHTML=`<p class="muted text-[12.5px]">No active waivers.</p>`;return}t.innerHTML=`<table class="w-full text-[12px]">
    <thead><tr class="text-left text-text-muted text-[12px] uppercase tracking-wide">
      <th class="py-1 pr-3">CVE</th><th class="py-1 pr-3">Expires</th><th class="py-1 pr-3">Approved by</th><th class="py-1">Reason</th>
    </tr></thead>
    <tbody>${i.map(e=>`<tr class="border-t border-border">
      <td class="py-1.5 pr-3 font-mono text-text-secondary">${y(e.cve)}</td>
      <td class="py-1.5 pr-3">${y(e.expires||`never`)}</td>
      <td class="py-1.5 pr-3">${y(e.approvedBy)}</td>
      <td class="py-1.5 text-text-secondary">${y(e.reason)}</td>
    </tr>`).join(``)}</tbody></table>`}function $a(){let e=document.getElementById(`supplyChainAttestation`);if(!e)return;if(Ua){e.innerHTML=`<p class="text-[12.5px] text-critical">${y(Ua)}</p>`;return}if(!U){e.innerHTML=`<p class="muted text-[12.5px]">Enter a tenant, repository, and digest to inspect the attestation.</p>`;return}let t=U.decision??{},n=t.result===`block`?`badge-failing`:t.result===`warn`?`badge-attention`:`badge-healthy`,r=U.scan?.vulnerabilities??[];e.innerHTML=`
    <div class="space-y-2">
      <div class="flex flex-wrap items-center gap-2">
        <span class="badge ${n}">${y(t.result||`unknown`)}</span>
        <span class="pill">${y(U.tenant)}</span>
        <span class="pill font-mono">${y(U.digest)}</span>
      </div>
      <dl class="grid grid-cols-2 gap-x-3 gap-y-1 text-[12px]">
        <dt class="text-text-muted">Repository</dt><dd class="font-mono text-text-secondary">${y(U.repo)}</dd>
        <dt class="text-text-muted">Signature</dt><dd class="text-text-secondary">${y(U.signature||`none`)}</dd>
        <dt class="text-text-muted">SBOM</dt><dd class="text-text-secondary">${y(U.sbom?.format||`missing`)}</dd>
        <dt class="text-text-muted">Created</dt><dd class="text-text-secondary">${y(S(U.createdAt))}</dd>
      </dl>
      ${t.reasons?.length?`<div class="text-[12px] text-warning">${y(t.reasons.join(`; `))}</div>`:``}
      <div>
        <div class="text-[12px] font-semibold uppercase tracking-wide text-text-muted mb-1">Vulnerabilities (${r.length})</div>
        ${r.length===0?`<p class="muted text-[12px]">No findings recorded.</p>`:`<div class="max-h-48 overflow-y-auto"><table class="w-full text-[12px]">
          <thead><tr class="text-left text-text-muted text-[12px] uppercase tracking-wide">
            <th class="py-1 pr-2">CVE</th><th class="py-1 pr-2">Severity</th><th class="py-1 pr-2">Package</th><th class="py-1">Fixed</th>
          </tr></thead>
          <tbody>${r.map(e=>`<tr class="border-t border-border">
            <td class="py-1 pr-2 font-mono">${y(e.id)}</td>
            <td class="py-1 pr-2">${y(e.severity)}</td>
            <td class="py-1 pr-2">${y(e.package)}</td>
            <td class="py-1">${y(e.fixedVersion||`—`)}</td>
          </tr>`).join(``)}</tbody></table></div>`}
      </div>
    </div>`}var W,G=[],eo=[],to=0,no=!1,ro=!1,io=null;function ao(e){W=e,document.getElementById(`newSetButton`)?.addEventListener(`click`,()=>Ao()),document.getElementById(`createPartitionButton`)?.addEventListener(`click`,()=>Ao()),document.getElementById(`manageSetsButton`)?.addEventListener(`click`,()=>Po()),document.getElementById(`partitionSearch`)?.addEventListener(`input`,lo),document.getElementById(`setCards`)?.addEventListener(`click`,e=>{let t=e.target.closest(`[data-open-set]`);t&&W.onOpenSet(t.dataset.openSet??``)}),document.getElementById(`setPage`)?.addEventListener(`click`,e=>{let t=e.target.closest(`[data-set-action],[data-set-partition],[data-set-remove],[data-open-set]`);if(!t)return;if(t.dataset.openSet!==void 0){W.onOpenSet(t.dataset.openSet);return}if(t.dataset.setPartition){W.onSelectPartition(t.dataset.setPartition);return}if(t.dataset.setRemove){Ro(W.getSelectedSet(),t.dataset.setRemove).catch(W.onError);return}let n=t.dataset.setAction;n===`add`&&Fo(W.getSelectedSet()),n===`unassign`&&Lo(W.getSelectedSet()),n===`new`&&Ao(),n===`edit`&&Ao(ho()),n===`subset`&&Ao(void 0,W.getSelectedSet()),n===`delete`&&No(ho()).catch(W.onError),n===`pin`&&Mo(ho()).catch(W.onError),n===`connections`&&W.onOpenConnections()}),co().catch(W.onError)}function oo(){let e=W?.getSelectedSet()??``;return e?e===`ungrouped`?`Ungrouped`:G.find(t=>t.id===e)?.name??`Set`:`Sets`}function so(){lo(),uo(),document.getElementById(`setPanel`)?.classList.contains(`active`)&&po()}async function co(){if(!ro){ro=!0;try{let[e,t]=await Promise.all([v(`/api/sets`),v(`/api/repos`).catch(()=>({repos:[]}))]);G=Array.isArray(e?.sets)?e.sets:[],to=Number(e?.ungrouped??0),eo=Array.isArray(t?.repos)?t.repos:[],no=!0,so(),W.onChanged?.()}finally{ro=!1}}}function lo(){let e=document.getElementById(`partitionList`);if(!e)return;if(!no){e.className=`set-tree text-sm text-text-muted`,e.textContent=`Loading sets…`;return}let t=document.getElementById(`partitionSearch`)?.value.trim().toLowerCase()??``,n=W.getSelectedSet(),r=W.getSelectedPartition(),i=new Map;for(let e of G){let t=e.parentId??``;i.has(t)||i.set(t,[]),i.get(t).push(e)}let a=G.filter(e=>!t||`${e.name} ${e.description??``} ${Object.values(e.labels??{}).join(` `)} ${(e.partitions??[]).join(` `)}`.toLowerCase().includes(t)),o=new Set(a.map(e=>e.id)),s=[],c=!n;s.push(`<button class="set-tree-row ${c?`active`:``}" data-open-set="">
    <span class="set-tree-chevron">▾</span><span class="set-tree-name">All sets</span><span class="set-tree-count">${G.length}</span>
    ${Do(To())}
  </button>`);let l=(e,a)=>{if(!o.has(e.id)&&!i.get(e.id)?.some(e=>o.has(e.id)))return;let c=(i.get(e.id)??[]).sort((e,t)=>e.name.localeCompare(t.name)),u=n===e.id,d=(e.partitions??[]).includes(r);s.push(`<div class="set-tree-row ${u?`active`:``}" style="padding-left:${8+a*12}px" data-open-set="${b(e.id)}" role="button" tabindex="0">
      <span class="set-tree-chevron">${c.length?`▾`:`•`}</span>
      <span class="set-tree-name" title="${b(e.name)}">${y(e.name)}</span>
      <span class="set-tree-count">${Co(e).length}</span>
      ${Do(wo(e))}
    </div>`);for(let e of c)l(e,a+1);if(u||d||t){let n=(e.partitions??[]).filter(n=>!t||n.toLowerCase().includes(t)||e.name.toLowerCase().includes(t)),i=n.slice(0,40);for(let e of i){let t=yo(e),n=e===r;s.push(`<div class="set-tree-row set-tree-partition ${n?`active`:``}" style="padding-left:${20+a*12}px" data-set-partition="${b(e)}" role="button" tabindex="0">
          <span class="status-dot status-dot-${b(bo(t))}"></span>
          <span class="set-tree-name">${y(e)}</span>
        </div>`)}n.length>i.length&&s.push(`<div class="set-tree-row set-tree-more" style="padding-left:${20+a*12}px" data-open-set="${b(e.id)}">+ ${n.length-i.length} more · view set</div>`)}};for(let e of(i.get(``)??[]).sort((e,t)=>Number(!!t.pinned)-Number(!!e.pinned)||e.name.localeCompare(t.name)))l(e,0);s.push(`<button class="set-tree-row ${n===`ungrouped`?`active`:``}" data-open-set="ungrouped">
    <span class="set-tree-chevron">•</span><span class="set-tree-name">Ungrouped</span><span class="set-tree-count">${to}</span>
  </button>`),t&&!a.length&&to===0&&s.push(`<div class="set-tree-empty">No sets or partitions match.</div>`),e.className=`set-tree`,e.innerHTML=s.join(``),e.querySelectorAll(`[data-open-set],[data-set-partition]`).forEach(e=>{e.addEventListener(`click`,e=>{let t=e.currentTarget;t.dataset.setPartition?W.onSelectPartition(t.dataset.setPartition):t.dataset.openSet!==void 0&&W.onOpenSet(t.dataset.openSet)}),e.addEventListener(`keydown`,e=>{(e.key===`Enter`||e.key===` `)&&(e.preventDefault(),e.currentTarget.click())})})}function uo(){let e=document.getElementById(`setCards`);if(!e)return;if(!no){e.innerHTML=`<div class="empty-state">Loading sets…</div>`;return}let t=G.filter(e=>!e.parentId).sort((e,t)=>Number(!!t.pinned)-Number(!!e.pinned)||e.name.localeCompare(t.name)).map(e=>fo(e));to>0&&t.push(`<button class="set-card" data-open-set="ungrouped">
      <div class="set-card-head"><span class="name">Ungrouped</span><span class="right">Open →</span></div>
      <div class="set-card-desc">Partitions that are not in any named set.</div>
      <div class="set-card-stats"><strong>${to} partitions</strong><span>·</span><span>ungrouped</span></div>
      <div class="set-card-foot"><span class="badge">Ungrouped</span><span class="action">View →</span></div>
    </button>`),e.innerHTML=t.length?t.join(``):`<div class="empty-state">No sets yet. Create one to group partitions.</div>`}function fo(e){let t=Co(e),n=Eo(t),r=t.length,i=G.filter(t=>t.parentId===e.id),a=Object.entries(e.labels??{}).slice(0,4).map(([e,t])=>`<span class="chip"><span class="k">${y(e)}</span> ${y(t)}</span>`).join(``);return`<button class="set-card" data-open-set="${b(e.id)}">
    <div class="set-card-head"><span class="name">${y(e.name)}</span><span class="right">Open →</span></div>
    <div class="set-card-desc">${y(e.description||`No description yet.`)}</div>
    ${a?`<div class="set-card-labels">${a}</div>`:``}
    <div class="set-card-stats"><strong>${r} partition${r===1?``:`s`}</strong><span>·</span><span>${i.length} subset${i.length===1?``:`s`}</span></div>
    ${Do(n,!0)}
    <div class="set-card-legend">${Oo(n)}</div>
    <div class="set-card-foot"><span class="badge">${i.length?`Nested set`:`Set`}</span><span class="action">View set →</span></div>
  </button>`}function po(){let e=document.getElementById(`setPage`);if(!e)return;let t=W.getSelectedSet();if(!t){e.innerHTML=`<div class="card empty-state">Select a set from the sidebar.</div>`;return}let n=t===`ungrouped`?mo():G.find(e=>e.id===t);if(!n){e.innerHTML=`<div class="card empty-state">Set not found.</div>`;return}let r=(n.partitions??[]).map(e=>({name:e,summary:yo(e),repo:So(e)})),i=n.id===`ungrouped`?n.partitions??[]:Co(n),a=Eo(i),o=(n.labels?.scope??``).toLowerCase()===`core`,s=G.filter(e=>e.parentId===n.id),c=n.parentId?G.find(e=>e.id===n.parentId):void 0,l=Object.entries(n.labels??{}).map(([e,t])=>`<span class="chip"><span class="k">${y(e)}</span> ${y(t)}</span>`).join(``),u=r.slice(0,50),d=u.map(({name:e,summary:t,repo:r})=>{let i=r.bindings?.find(t=>t.partition===e)??(r.partition===e?{partition:e,path:r.path}:void 0),a=r.sourceType===`native`,s=a?`/partitions/${e}`:i?.path||`/partitions/${e}/payloads/aws`;return`<div class="set-app-row set-app-${b(t?.health??`neutral`)}" data-set-app="${b(e)}">
      <div class="set-app-main">
        <div class="set-app-head">
          <span class="set-app-name">${y(e)}</span>
          <span class="set-app-status"><span class="status-dot status-dot-${b(bo(t))}"></span> ${y(t?.displayStatus??t?.health??`Unknown`)}</span>
        </div>
        <div class="set-app-sub">
          <span class="set-app-source">${a?`Native platform`:y(r.name)}</span>
          <span class="set-app-path mono">${y(s)}</span>
        </div>
        <div class="set-app-tags">
          ${_o(t)}
          ${vo(t)}
        </div>
      </div>
      <div class="set-app-right">
        <span class="${a?`assign-ok`:o?`assign-none`:`assign-ok`}">${a?`Native ✓`:o?`Native`:`Assigned ✓`}</span>
        <div class="set-row-actions">
          <button class="btn-secondary" style="padding:2px 8px;font-size: 12px;" data-set-partition="${b(e)}">Open →</button>
          ${n.id===`ungrouped`?``:`<button class="btn-ghost" style="padding:2px 8px;font-size: 12px;" data-set-remove="${b(e)}">Unassign</button>`}
        </div>
      </div>
    </div>`}).join(``),f=s.map(e=>`<button class="subset-card" data-open-set="${b(e.id)}">
    <div class="name">${y(e.name)}</div>
    <div class="meta">${e.partitionCount??e.partitions?.length??0} partitions</div>
    <div class="foot"><span class="badge">${e.partitions?.length?`Nested set`:`empty`}</span><span style="margin-left:auto;color:var(--ui-accent);font-size: 12px;">Open →</span></div>
  </button>`).join(``),p=i.map(e=>({name:e,repo:So(e)})),m=p.filter(e=>e.repo).length,h=p.length-m;e.innerHTML=`
    <div class="set-page">
      <section class="card set-hero">
        <div class="set-hero-top">
          <div>
            <p class="set-desc">${y(n.description||`No description yet.`)}</p>
            <div class="chip-row">
              ${c?`<span class="chip"><span class="k">parent</span> ${y(c.name)}</span>`:``}
              ${l}
            </div>
          </div>
          <div class="right">
            ${n.id===`ungrouped`?`
              <button class="btn-primary" data-set-action="new">Create a set</button>
            `:`
              <button class="btn-primary" data-set-action="add">Add partitions</button>
              ${r.length?`<button class="btn-secondary" data-set-action="unassign">Unassign</button>`:``}
              <button class="btn-secondary" data-set-action="subset">New subset</button>
              <button class="btn-secondary" data-set-action="edit">Edit set</button>
              <button class="btn-ghost" data-set-action="pin">${n.pinned?`★ Pinned`:`☆ Pin`}</button>
            `}
          </div>
        </div>
        <div class="set-stats">
          <strong>${i.length} partition${i.length===1?``:`s`}</strong><span class="sep">·</span>
          <span><span class="status-dot status-dot-healthy"></span> ${a.healthy} healthy</span>
          <span><span class="status-dot status-dot-pending"></span> ${a.progressing} progressing</span>
          <span><span class="status-dot status-dot-attention"></span> ${a.attention} attention</span>
          <span class="right">${s.length} subsets · ${o?`native platform`:`${h} unassigned`}</span>
        </div>
      </section>
      <div class="set-page-layout">
        <div class="set-page-main">
          ${s.length?`<section class="card"><div class="card-header"><h2 class="card-title">Subsets</h2></div><div class="subset-grid">${f}</div></section>`:``}
          <section class="card">
            <div class="card-header"><div class="flex items-center gap-2"><h2 class="card-title">Partitions</h2><span class="pill">${r.length}</span></div><p class="muted">Only partitions in this set are listed here.</p></div>
            ${u.length?`<div class="set-app-list">${d}</div>`:`<div class="empty-state">${s.length?`No direct partitions. Open a subset to see its partitions.`:n.id===`ungrouped`?`No ungrouped partitions.`:`This set has no partitions yet. <button class="btn-secondary" data-set-action="add">Add partitions</button>`}</div>`}
            ${r.length>u.length?`<div class="set-table-more">Showing 1–${u.length} of ${r.length}. Use the set picker to search.</div>`:``}
          </section>
        </div>
        <div class="set-page-side">
          <section class="card">
            <div class="card-header"><h2 class="card-title">Health rollup</h2><p class="muted">Includes this set and child sets.</p></div>
            <div class="health-rollup-bar">${Do(a,!0)}</div>
            <div class="rollup-legend">
              ${ko(`Healthy`,a.healthy,`healthy`)}
              ${ko(`Progressing`,a.progressing,`pending`)}
              ${ko(`Observed`,a.observed,`neutral`)}
              ${ko(`Attention`,a.attention,`attention`)}
              ${ko(`Failing`,a.failing,`failing`)}
            </div>
            <div class="set-divider"></div>
            <div class="kv-list">
              ${o?`<div class="kv-row"><span class="kv-label">Assignment</span><span class="kv-value">native platform · no repo binding</span></div>`:`
              <div class="kv-row"><span class="kv-label">Assigned</span><span class="kv-value">${m} of ${i.length}</span></div>
              <div class="kv-row"><span class="kv-label">Unassigned</span><span class="kv-value" style="color:${h?`var(--ui-amber)`:`inherit`}">${h}</span></div>`}
              <div class="kv-row"><span class="kv-label">Sources</span><span class="kv-value">${[...new Set(p.map(e=>e.repo?.name).filter(Boolean))].join(`, `)||`—`}</span></div>
              <div class="kv-row"><span class="kv-label">Pushers</span><span class="kv-value">${[...new Set(p.map(e=>e.repo?.pusher).filter(Boolean))].join(`, `)||`—`}</span></div>
            </div>
            <button class="btn-secondary" style="margin-top:9px;" data-set-action="connections">Manage in Connections →</button>
          </section>
          <section class="card">
            <div class="card-header"><h2 class="card-title">Set details</h2><span class="pill">virtual</span></div>
            <div class="kv-list">
              <div class="kv-row"><span class="kv-label">Parent</span><span class="kv-value">${c?y(c.name):`—`}</span></div>
              <div class="kv-row"><span class="kv-label">Visibility</span><span class="kv-value">all users · contents filtered by ACL</span></div>
              <div class="kv-row"><span class="kv-label">Members</span><span class="kv-value">${i.length} partitions · ${s.length} subsets</span></div>
              <div class="kv-row"><span class="kv-label">Ownership</span><span class="kv-value">navigation only</span></div>
              <div class="kv-row"><span class="kv-label">Created</span><span class="kv-value">${n.createdAt?S(n.createdAt):`—`}</span></div>
              <div class="kv-row"><span class="kv-label">Updated</span><span class="kv-value">${n.updatedAt?S(n.updatedAt):`—`}</span></div>
            </div>
            <div class="desc" style="margin-top:8px;color:var(--ui-faint);font-size: 12px;">Delete is disabled while the set contains partitions or subsets.</div>
            ${n.id===`ungrouped`?``:`<div style="display:flex;gap:5px;margin-top:8px;">
              <button class="btn-secondary" data-set-action="edit">Move / edit</button>
              <button class="btn-ghost" data-set-action="delete" ${r.length||s.length?`disabled`:``}>Delete</button>
            </div>`}
          </section>
        </div>
      </div>
    </div>`}function mo(){let e=new Set;for(let t of G)for(let n of t.partitions??[])e.add(n);let t=(W.getOverview()?.partitions??[]).map(e=>String(e.name)).filter(t=>!e.has(t));return{id:`ungrouped`,name:`Ungrouped`,description:`Partitions that are not in any named set.`,partitions:t,partitionCount:t.length}}function ho(){let e=W.getSelectedSet();return e===`ungrouped`?mo():G.find(t=>t.id===e)}function go(e){let t=String(e??``).trim().toLowerCase();return t===`bluegreen`?`Blue / Green`:t===`canary`?`Canary`:t===`rolling`?`Rolling`:e?e.charAt(0).toUpperCase()+e.slice(1):`Rollout`}function _o(e){let t=Array.isArray(e?.rolloutStrategies)?e.rolloutStrategies:[];return t.length?t.map(e=>`<span class="rollout-badge rollout-badge-${b(String(e??``).trim().toLowerCase())}" title="Progressive delivery strategy">${y(go(e))}</span>`).join(``):`<span class="set-app-tag set-app-tag-muted">No rollout</span>`}function vo(e){let t=Array.isArray(e?.rolloutHealthChecks)?e.rolloutHealthChecks:[];if(!t.length)return``;let n=t.length===1?`1 health query`:`${t.length} health queries`;return`<span class="set-app-tag set-app-tag-query" title="${b(t.join(`, `))}">${y(n)}</span>`}function yo(e){return(W.getOverview()?.partitions??[]).find(t=>t.name===e)}function bo(e){return e?.locked?`locked`:e?.health??`neutral`}var xo={name:`native`,pusher:``,sourceType:`native`,description:`Native platform source; no repository required`,bindings:[]};function So(e){return eo.find(t=>(t.bindings??[]).some(t=>t.partition===e)||t.partition===e)??xo}function Co(e){let t=new Set(e.partitions??[]);for(let n of G.filter(t=>t.parentId===e.id))for(let e of Co(n))t.add(e);return[...t].sort()}function wo(e){return Eo(Co(e))}function To(){return Eo((W.getOverview()?.partitions??[]).map(e=>e.name))}function Eo(e){let t={healthy:0,progressing:0,observed:0,attention:0,failing:0};for(let n of e){let e=yo(n),r=String(e?.health??``).toLowerCase();r===`healthy`?t.healthy++:r===`failing`?t.failing++:r===`attention`?t.attention++:r===`progressing`||r===`pending`?t.progressing++:t.observed++}return t}function Do(e,t=!1){if(!(e.healthy+e.progressing+e.observed+e.attention+e.failing))return`<span class="rollup-bar ${t?`large`:``} empty"></span>`;let n=(e,t)=>t?`<span class="seg ${e}" style="flex:${t}"></span>`:``;return`<span class="rollup-bar ${t?`large`:``}" title="${e.healthy} healthy · ${e.progressing} progressing · ${e.observed} observed · ${e.attention} attention · ${e.failing} failing">
    ${n(`healthy`,e.healthy)}${n(`progressing`,e.progressing)}${n(`neutral`,e.observed)}${n(`attention`,e.attention)}${n(`failing`,e.failing)}
  </span>`}function Oo(e){return[e.healthy?`<span class="item"><span class="status-dot status-dot-healthy"></span> ${e.healthy} healthy</span>`:``,e.progressing?`<span class="item"><span class="status-dot status-dot-pending"></span> ${e.progressing} progressing</span>`:``,e.observed?`<span class="item"><span class="status-dot status-dot-neutral"></span> ${e.observed} observed</span>`:``,e.attention?`<span class="item"><span class="status-dot status-dot-attention"></span> ${e.attention} attention</span>`:``,e.failing?`<span class="item"><span class="status-dot status-dot-failing"></span> ${e.failing} failing</span>`:``].filter(Boolean).join(``)}function ko(e,t,n){return`<div class="rollup-legend-row"><span class="status-dot status-dot-${n}"></span><span class="label">${y(e)}</span><span class="value">${t}</span></div>`}function Ao(e,t){let n=!!(e&&e.id!==`ungrouped`),r=e?.parentId??t??``,i=G.filter(t=>t.id!==e?.id).map(e=>`<option value="${b(e.id)}"${e.id===r?` selected`:``}>${y(e.name)}</option>`).join(``);Bo(`<div class="set-modal-head"><h2>${n?`Edit set`:`New set`}</h2><button class="btn-ghost" data-modal-close>×</button></div>
    <div class="set-modal-body">
      <label class="field"><span>Name</span><input id="setModalName" class="input" value="${b(e?.name??``)}" placeholder="Payments"></label>
      <label class="field"><span>Description</span><textarea id="setModalDescription" class="textarea" rows="3" placeholder="Customer payment services for Department X in AWS production.">${y(e?.description??``)}</textarea></label>
      <label class="field"><span>Parent set</span><select id="setModalParent" class="input"><option value="">— no parent —</option>${i}</select></label>
      <label class="field"><span>Labels (key=value per line)</span><textarea id="setModalLabels" class="textarea" rows="3" placeholder="department=Department X&#10;cloud=aws&#10;env=prod">${Object.entries(e?.labels??{}).map(([e,t])=>`${e}=${t}`).join(`
`)}</textarea></label>
      <label class="set-modal-check"><input id="setModalPinned" type="checkbox" ${e?.pinned?`checked`:``}> Pin this set</label>
    </div>
    <div class="set-modal-actions"><button class="btn-ghost" data-modal-close>Cancel</button><button class="btn-primary" id="setModalSave">${n?`Save`:`Create set`}</button></div>`),document.getElementById(`setModalSave`)?.addEventListener(`click`,()=>jo(e).catch(W.onError))}async function jo(e){let t=document.getElementById(`setModalName`)?.value.trim()??``;if(!t){W.onToast(`Set name is required.`,`error`);return}let n=document.getElementById(`setModalDescription`)?.value.trim()??``,r=document.getElementById(`setModalParent`)?.value??``,i=document.getElementById(`setModalPinned`)?.checked??!1,a={};for(let e of(document.getElementById(`setModalLabels`)?.value??``).split(`
`)){let t=e.indexOf(`=`);t>0&&(a[e.slice(0,t).trim()]=e.slice(t+1).trim())}let o={name:t,description:n,parentId:r,labels:a,pinned:i};e&&e.id!==`ungrouped`?(await v(`/api/sets/${encodeURIComponent(e.id)}`,{method:`PATCH`,headers:{"Content-Type":`application/json`},body:JSON.stringify(o)}),W.onToast(`Set updated.`,`success`)):(await v(`/api/sets`,{method:`POST`,headers:{"Content-Type":`application/json`},body:JSON.stringify(o)}),W.onToast(`Set created.`,`success`)),Vo(),await co()}async function Mo(e){!e||e.id===`ungrouped`||(await v(`/api/sets/${encodeURIComponent(e.id)}`,{method:`PATCH`,headers:{"Content-Type":`application/json`},body:JSON.stringify({...e,pinned:!e.pinned})}),await co())}async function No(e){if(!(!e||e.id===`ungrouped`)&&window.confirm(`Delete set "${e.name}"?`))try{await v(`/api/sets/${encodeURIComponent(e.id)}`,{method:`DELETE`}),W.onToast(`Set deleted.`,`success`),Vo(),W.onOpenSet(``),await co()}catch(e){W.onToast(e?.message?.includes(`not empty`)?`Move partitions and subsets first.`:e?.message??`Could not delete set.`,`error`)}}function Po(){Bo(`<div class="set-modal-head"><h2>Manage sets</h2><button class="btn-ghost" data-modal-close>×</button></div>
    <div class="set-modal-body"><div class="set-picker-list">${G.map(e=>{let t=e.parentId?G.find(t=>t.id===e.parentId):void 0;return`<div class="set-picker-row">
      <span class="set-manage-name">${y(e.name)}</span>
      <span class="pill">${e.partitionCount??e.partitions?.length??0} partitions${t?` · ${y(t.name)}`:``}</span>
      <button class="btn-secondary" style="padding:2px 7px;font-size: 12px;" data-manage-edit="${b(e.id)}">Edit</button>
      <button class="btn-ghost" style="padding:2px 7px;font-size: 12px;" data-manage-delete="${b(e.id)}">Delete</button>
    </div>`}).join(``)||`<div class="empty-state">No sets yet.</div>`}</div></div>
    <div class="set-modal-actions"><button class="btn-ghost" data-modal-close>Close</button><button class="btn-primary" id="setManageNew">New set</button></div>`),document.getElementById(`setManageNew`)?.addEventListener(`click`,()=>Ao()),io?.addEventListener(`click`,e=>{let t=e.target,n=t.closest(`[data-manage-edit]`);if(n){Ao(G.find(e=>e.id===n.dataset.manageEdit));return}let r=t.closest(`[data-manage-delete]`);if(r){let e=G.find(e=>e.id===r.dataset.manageDelete);e&&No(e).then(()=>{Vo(),Po()}).catch(W.onError)}})}function Fo(e){if(!e||e===`ungrouped`)return;let t=G.find(t=>t.id===e);if(!t)return;let n=(W.getOverview()?.partitions??[]).map(e=>String(e.name)).sort(),r=new Set(t.partitions??[]),i=n.map(e=>`<label class="set-picker-row"><input type="checkbox" value="${b(e)}" ${r.has(e)?`checked`:``}> <span>${y(e)}</span>${So(e)?`<span class="pill">${y(So(e).name)}</span>`:`<span class="pill">unassigned</span>`}</label>`).join(``);Bo(`<div class="set-modal-head"><h2>Add partitions to ${y(t.name)}</h2><button class="btn-ghost" data-modal-close>×</button></div>
    <div class="set-modal-body">
      <input id="setPickerSearch" class="input" placeholder="Search partitions…">
      <div class="set-picker-list" id="setPickerList">${i||`<div class="empty-state">No partitions available.</div>`}</div>
    </div>
    <div class="set-modal-actions"><button class="btn-ghost" data-modal-close>Cancel</button><button class="btn-primary" id="setPickerSave">Save</button></div>`),document.getElementById(`setPickerSearch`)?.addEventListener(`input`,e=>{let t=e.target.value.toLowerCase();document.querySelectorAll(`#setPickerList .set-picker-row`).forEach(e=>{e.style.display=e.textContent?.toLowerCase().includes(t)?``:`none`})}),document.getElementById(`setPickerSave`)?.addEventListener(`click`,()=>Io(e,r).catch(W.onError))}async function Io(e,t){let n=new Set;document.querySelectorAll(`#setPickerList input[type=checkbox]`).forEach(e=>{e.checked&&n.add(e.value)});let r=[...n].filter(e=>!t.has(e)),i=[...t].filter(e=>!n.has(e));await v(`/api/sets/${encodeURIComponent(e)}/partitions`,{method:`POST`,headers:{"Content-Type":`application/json`},body:JSON.stringify({add:r,remove:i})}),Vo(),W.onToast(`Set members updated.`,`success`),await co()}function Lo(e){if(!e||e===`ungrouped`)return;let t=G.find(t=>t.id===e);if(!t)return;let n=[...t.partitions??[]].sort();if(!n.length){W.onToast(`This set has no partitions to unassign.`,`info`);return}let r=n.map(e=>`<label class="set-picker-row"><input type="checkbox" value="${b(e)}"> <span>${y(e)}</span></label>`).join(``);Bo(`<div class="set-modal-head"><h2>Unassign partitions from ${y(t.name)}</h2><button class="btn-ghost" data-modal-close>×</button></div>
    <div class="set-modal-body">
      <input id="setUnassignSearch" class="input" placeholder="Search partitions…">
      <div class="set-picker-list" id="setUnassignList">${r}</div>
    </div>
    <div class="set-modal-actions"><button class="btn-ghost" data-modal-close>Cancel</button><button class="btn-primary" id="setUnassignSave">Unassign selected</button></div>`),document.getElementById(`setUnassignSearch`)?.addEventListener(`input`,e=>{let t=e.target.value.toLowerCase();document.querySelectorAll(`#setUnassignList .set-picker-row`).forEach(e=>{e.style.display=e.textContent?.toLowerCase().includes(t)?``:`none`})}),document.getElementById(`setUnassignSave`)?.addEventListener(`click`,()=>{let t=[...document.querySelectorAll(`#setUnassignList input[type=checkbox]:checked`)].map(e=>e.value);if(!t.length){W.onToast(`Select at least one partition.`,`error`);return}zo(e,t).catch(W.onError)})}async function Ro(e,t){!e||e===`ungrouped`||!t||window.confirm(`Remove "${t}" from this set?`)&&await zo(e,[t])}async function zo(e,t){!e||e===`ungrouped`||!t.length||(await v(`/api/sets/${encodeURIComponent(e)}/partitions`,{method:`POST`,headers:{"Content-Type":`application/json`},body:JSON.stringify({remove:t})}),Vo(),W.onToast(`Unassigned ${t.length} partition${t.length===1?``:`s`} from the set.`,`success`),await co())}function Bo(e){Vo();let t=document.getElementById(`setModalRoot`);t&&(io=document.createElement(`div`),io.className=`set-modal-backdrop`,io.innerHTML=`<div class="set-modal" role="dialog" aria-modal="true">${e}</div>`,t.appendChild(io),io.addEventListener(`click`,e=>{(e.target===io||e.target.closest(`[data-modal-close]`))&&Vo()}))}function Vo(){io?.remove(),io=null}var K=ce();_e();var Ho=0,Uo=0,Wo=0,Go=0,Ko=or({getSelectedPartition:()=>K.selectedPartition,onOpenPartition:e=>{Os(e).catch($)},onOpenConnections:()=>J(`registryPanel`),onToast:C,onError:$}),qo=`guardian.refreshIntervalMs`;try{let e=localStorage.getItem(qo);if(e!==null){let t=Number(e);Number.isFinite(t)&&t>=1e3&&t<=12e4&&(K.refreshIntervalMs=t)}}catch{}var Jo=1e3,Yo=12e4;function Xo(){return K.refreshIntervalMs}function Zo(){return Math.max(2e3,Math.floor(Xo()/5))}function Qo(){return Math.min(Yo,Xo()*3)}function $o(){return Math.min(Yo,Xo()*3)}var es=6e4,ts=6e4,ns=`strata.theme`,rs=`guardian.theme`,is=[`system`,`midnight`,`daylight`,`graphite`,`ocean`,`forest`];function as(e){if(e!==`system`)return is.includes(e)?e:`midnight`;try{return window.matchMedia(`(prefers-color-scheme: light)`).matches?`daylight`:`midnight`}catch{return`midnight`}}function os(){let e=document.getElementById(`themeSelect`),t=`system`;try{let e=localStorage.getItem(ns)||localStorage.getItem(rs);e&&is.includes(e)&&(t=e)}catch{}ss(t),cs(),e&&(e.value=t,e.addEventListener(`change`,()=>ss(e.value)))}function ss(e){let t=is.includes(e)?e:`system`,n=as(t);document.documentElement.setAttribute(`data-theme`,n),document.documentElement.dataset.themePreference=t;try{localStorage.setItem(ns,t)}catch{}let r=document.getElementById(`themeSelect`);r&&r.value!==t&&(r.value=t),window.dispatchEvent(new CustomEvent(`strata:themechange`,{detail:{preference:t,resolved:n}}))}function cs(){try{window.matchMedia(`(prefers-color-scheme: light)`).addEventListener?.(`change`,()=>{let e=`system`;try{e=localStorage.getItem(ns)||`system`}catch{}e===`system`&&ss(`system`)})}catch{}}function ls(){let e=document.getElementById(`sidebarToggle`),t=document.getElementById(`sidebar`),n=document.getElementById(`sidebarBackdrop`);if(!e||!t||!n)return;let r=r=>{t.classList.toggle(`is-open`,r),n.hidden=!r,e.setAttribute(`aria-expanded`,String(r))};e.addEventListener(`click`,()=>r(!t.classList.contains(`is-open`))),n.addEventListener(`click`,()=>r(!1)),t.addEventListener(`click`,e=>{e.target.closest(`.nav-item`)&&r(!1)}),window.addEventListener(`resize`,()=>{window.innerWidth>900&&r(!1)})}function us(){let e=window.location.hostname||`localhost`,t=window.location.protocol===`https:`?`https:`:`http:`,n=e===`localhost`||e===`127.0.0.1`||e===`::1`||e===`[::1]`,r=/^\d{1,3}(?:\.\d{1,3}){3}$/.test(e)||e.includes(`:`);if(!n&&!r){let n=e.indexOf(`.`);if(n>0)return`${t}//agent.${e.slice(n+1)}`}return`${t}//${e.includes(`:`)&&!e.startsWith(`[`)?`[${e}]`:e}:9191`}function ds(){return(window.STRATA_AGENT_URL||us()).replace(/\/$/,``)}function fs(){let e=`Guardian · ${window.location.pathname}${window.location.search}`;return`${ds()}/embed/ask?context=${encodeURIComponent(e)}`}function ps(){let e=document.getElementById(`askStrataDrawer`),t=document.getElementById(`askStrataFrame`),n=document.getElementById(`askStrataExternal`),r=document.getElementById(`askStrataClose`),i=null,a=document.getElementById(`askStrataButton`),o=()=>{let o=fs();t&&(t.src=o),n&&(n.href=o),i=document.activeElement,e&&(e.hidden=!1),a?.setAttribute(`aria-expanded`,`true`),window.setTimeout(()=>r?.focus(),30)},s=()=>{e&&(e.hidden=!0),a?.setAttribute(`aria-expanded`,`false`),i?.focus()};a?.addEventListener(`click`,()=>{e?.hidden===!1?s():o()}),r?.addEventListener(`click`,s),e?.addEventListener(`click`,t=>{t.target===e&&s()}),window.addEventListener(`keydown`,t=>{if(!e||e.hidden)return;if(t.key===`Escape`){s();return}if(t.key!==`Tab`)return;let n=Array.from(e.querySelectorAll(`a[href], button:not([disabled]), iframe, input, select, textarea, [tabindex]:not([tabindex="-1"])`));if(n.length===0)return;let r=n[0],i=n[n.length-1];t.shiftKey&&document.activeElement===r?(t.preventDefault(),i.focus()):!t.shiftKey&&document.activeElement===i&&(t.preventDefault(),r.focus())})}var ms=[],q=0;function hs(){let e=[[`Overview`,`overviewPanel`],[`Traffic`,`trafficPanel`],[`Topology`,`topologyPanel`],[`Rollouts`,`rolloutsPanel`],[`Feature flags`,`flagsPanel`],[`History`,`historyPanel`],[`Scan & Import`,`scanPanel`],[`Unmanaged Stacks`,`unmanagedPanel`],[`Pushers & Repos`,`registryPanel`],[`Build`,`builderPanel`],[`Runbooks`,`runbooksPanel`],[`Supply chain`,`supplyChainPanel`]].map(([e,t])=>({group:`Go to`,label:e,hint:`panel`,run:()=>J(t)}));for(let t of K.overview?.partitions??[])e.push({group:`Partitions`,label:t.name,hint:t.health??`partition`,run:()=>{Os(t.name).catch($)}});return e}function gs(e=``){let t=document.getElementById(`commandList`);if(!t)return;let n=e.trim().toLowerCase(),r=ms.filter(e=>`${e.group} ${e.label}`.toLowerCase().includes(n));if(q=Math.max(0,Math.min(q,r.length-1)),r.length===0){t.innerHTML=`<div class="command-empty">No matching commands.</div>`;return}let i=``;t.innerHTML=r.map((e,t)=>{let n=e.group===i?``:`<div class="command-group">${y(e.group)}</div>`;return i=e.group,`${n}<button type="button" class="command-item${t===q?` is-active`:``}" data-command-index="${t}">
      <span>${y(e.label)}</span>
      ${e.hint?`<kbd>${y(e.hint)}</kbd>`:``}
    </button>`}).join(``),t.querySelectorAll(`[data-command-index]`).forEach(e=>{e.addEventListener(`click`,()=>{let t=r[Number(e.dataset.commandIndex)];t&&(vs(),t.run())})}),t.querySelector(`.command-item.is-active`)?.scrollIntoView({block:`nearest`})}function _s(){ms=hs(),q=0;let e=document.getElementById(`commandPalette`),t=document.getElementById(`commandSearch`);!e||!t||(e.classList.remove(`hidden`),t.value=``,gs(),window.setTimeout(()=>t.focus(),20))}function vs(){document.getElementById(`commandPalette`)?.classList.add(`hidden`)}function ys(){document.getElementById(`commandTrigger`)?.addEventListener(`click`,_s);let e=document.getElementById(`commandPalette`),t=document.getElementById(`commandSearch`);e?.addEventListener(`click`,t=>{t.target===e&&vs()}),t?.addEventListener(`input`,()=>{q=0,gs(t.value)}),t?.addEventListener(`keydown`,e=>{let n=ms.filter(e=>`${e.group} ${e.label}`.toLowerCase().includes(t.value.trim().toLowerCase()));if(e.key===`ArrowDown`)e.preventDefault(),q=Math.min(q+1,n.length-1),gs(t.value);else if(e.key===`ArrowUp`)e.preventDefault(),q=Math.max(q-1,0),gs(t.value);else if(e.key===`Enter`){e.preventDefault();let t=n[q];t&&(vs(),t.run())}else e.key===`Escape`&&vs()}),window.addEventListener(`keydown`,t=>{if(e&&!e.classList.contains(`hidden`)&&t.key===`Tab`){let n=e.querySelector(`.command-palette-card`);if(n){let e=Array.from(n.querySelectorAll(`input, button:not([disabled]), a[href], [tabindex]:not([tabindex="-1"])`));if(e.length>0){let n=e[0],r=e[e.length-1];t.shiftKey&&document.activeElement===n?(t.preventDefault(),r.focus()):!t.shiftKey&&document.activeElement===r&&(t.preventDefault(),n.focus())}}}let n=t.target,r=n?.tagName===`INPUT`||n?.tagName===`TEXTAREA`||n?.isContentEditable;if((t.metaKey||t.ctrlKey)&&t.key.toLowerCase()===`k`){t.preventDefault(),e?.classList.contains(`hidden`)?_s():vs();return}!r&&t.key===`/`&&(t.preventDefault(),_s())})}document.addEventListener(`DOMContentLoaded`,()=>{se({icons:{LayoutGrid:m,Link2:h,ClipboardCheck:u,Workflow:ae,Network:ee,GitBranch:p,History:ne,Radar:te,Sparkles:ie,ShieldCheck:re,ExternalLink:f,X:oe,Menu:_,ListChecks:g,Database:d},attrs:{"stroke-width":1.75}}),os(),ys(),ps(),ls(),ks(),Ql(),bs().catch($)});async function bs(){J(K.activePanel,K.selectedPartition?`existing`:void 0),await Ds(),xs(),K.activePanel===`rolloutsPanel`&&K.selectedPartition&&Ts()}function xs(){K.refreshTimer!==void 0&&window.clearTimeout(K.refreshTimer),K.refreshTimer=window.setTimeout(async()=>{try{await Ds(K.activePanel!==`historyPanel`&&K.activePanel!==`rolloutsPanel`)}catch{}finally{xs()}},Ss())}function Ss(){return document.hidden?Qo():Date.now()<K.fastRefreshUntil||Cs()?Zo():Xo()}function Cs(){let e=K.detail;if(!e)return!1;if(String(e?.health?.status??``).toLowerCase()===`pending`)return!0;let t=Array.isArray(e?.intents)?e.intents:[];for(let e of t)switch(String(e?.status??``)){case`Checking`:case`Diffing`:case`Applying`:case`Destroying`:case`Ready`:case`Blocked`:return!0;default:break}return(Array.isArray(e?.health?.services)?e.health.services:[]).some(e=>e?.taskActive===!0)}function ws(e=es){let t=Date.now()+e;t>K.fastRefreshUntil&&(K.fastRefreshUntil=t)}function Ts(){K.rolloutsRefreshTimer!==void 0&&window.clearTimeout(K.rolloutsRefreshTimer),K.rolloutsRefreshTimer=window.setTimeout(async()=>{try{K.activePanel===`rolloutsPanel`&&await Vs(!0),K.activePanel===`flagsPanel`&&await Fs(!0)}catch{}finally{Ts()}},$o())}function Es(){K.rolloutsRefreshTimer!==void 0&&(window.clearTimeout(K.rolloutsRefreshTimer),K.rolloutsRefreshTimer=void 0)}async function Ds(e=!0){ye(`Refreshing…`),K.overview=await v(`/api/overview`),Hs(),Us(),K.activePanel===`trafficPanel`&&yn(!0).catch($);let t=K.selectedPartition,n=(K.overview?.partitions??[]).map(e=>e.name);if(!t&&n.length>0&&[`topologyPanel`,`rolloutsPanel`,`historyPanel`].includes(K.activePanel)){await Os(n[0],!1),ye(`Updated just now`);return}t&&n.includes(t)&&e?await Os(t,!1):n.length||(K.selectedPartition=``,K.detail=null,K.history=null,K.rollouts=null,K.rolloutExecutions=[],K.flags=null,K.flagsLoading=!1,K.flagsError=``,K.expandedRolloutKeys={},Ys(),Y(),vc(),yc(),ol(),As()),K.selectedPartition||Ys(),ye(`Updated just now`)}async function Os(e,t=!0){if(!e)return;let n=++Ho;ws();let r=K.selectedPartition===e;K.selectedPartition=e,K.activityDrawer={intentName:``,data:null,loading:!1,error:``},r||(K.expandedAssetKey=``,K.expandedRolloutKeys={},K.diagnosticDetails={},K.detail=null,K.history=null,K.historyLoading=!1,K.historyError=``,K.rollouts=null,K.rolloutsLoading=!1,K.rolloutsError=``,K.rolloutExecutions=[],K.rolloutExecutionsLoading=!1,K.rolloutExecutionsError=``,K.flags=null,K.flagsLoading=!1,K.flagsError=``),As(),Us(),r||(Ys(),Y(),vc(),yc(),ol(),X());let i;try{i=await v(`/api/partitions/${encodeURIComponent(e)}`)}catch(t){if(n===Ho&&K.selectedPartition===e){let n=document.getElementById(`heroContent`);n&&(n.className=`empty-state text-sm text-text-muted`,n.textContent=`Could not load ${e}: ${t instanceof Error?t.message:`request failed`}`)}throw t}n!==Ho||K.selectedPartition!==e||(K.detail=i,Ys(),Y(),vc(),yc(),ol(),X(),K.activePanel===`historyPanel`&&Bs().catch($),K.activePanel===`rolloutsPanel`&&(Vs(r).catch($),Ts()),K.activePanel===`flagsPanel`&&(Fs(r).catch($),Ts()),K.activePanel===`builderPanel`&&!r&&Ko.render())}function J(e,t){K.activePanel=e,As(),document.querySelectorAll(`.panel`).forEach(t=>{let n=t.id===e;t.classList.toggle(`active`,n),t.classList.toggle(`hidden`,!n)}),document.querySelectorAll(`[data-tab-target]`).forEach(t=>{t.classList.toggle(`active`,t.dataset.tabTarget===e)});let n=[`topologyPanel`,`rolloutsPanel`,`flagsPanel`,`historyPanel`,`setPanel`].includes(e)?`overviewPanel`:e===`scanPanel`?`unmanagedPanel`:e;document.querySelectorAll(`.nav-item[data-tab-target]`).forEach(e=>{let t=e.dataset.tabTarget===n;e.classList.toggle(`active`,t),t?e.setAttribute(`aria-current`,`page`):e.removeAttribute(`aria-current`)}),document.querySelectorAll(`[data-adopt-tab]`).forEach(t=>{t.classList.toggle(`active`,t.dataset.adoptTab===e)});let r=t===`existing`?K.selectedPartition:``,i=t===`new`;if(Us(),Ys(),Y(),vc(),yc(),(e===`scanPanel`||e===`unmanagedPanel`)&&(nt({targetPartition:r,resetTarget:i}),dn({targetPartition:r,resetTarget:i})),[`topologyPanel`,`rolloutsPanel`,`historyPanel`].includes(e)&&!K.selectedPartition){let e=(K.overview?.partitions??[])[0]?.name;e&&Os(e,!1).catch($)}e===`registryPanel`&&Bt({targetPartition:r,resetTarget:i}),e===`builderPanel`&&(t===`new`?Ko.open():t===`existing`&&K.selectedPartition?Ko.open(K.selectedPartition):Ko.render()),e===`trafficPanel`&&yn(!0).catch($),e===`runbooksPanel`&&ja().catch($),e===`supplyChainPanel`&&qa().catch($),X(),so(),e===`historyPanel`&&K.selectedPartition&&Bs().catch($),e===`rolloutsPanel`&&K.selectedPartition&&(Vs(!0).catch($),Ts()),e===`flagsPanel`&&K.selectedPartition&&(Fs(!0).catch($),Ts()),e!==`rolloutsPanel`&&e!==`flagsPanel`&&Es()}function ks(){let e=new URLSearchParams(window.location.search),t=e.get(`partition`);t&&(K.selectedPartition=t.trim());let n=e.get(`set`);n&&(K.selectedSet=n.trim());let r=e.get(`panel`);[`overviewPanel`,`trafficPanel`,`builderPanel`,`runbooksPanel`,`supplyChainPanel`,`topologyPanel`,`rolloutsPanel`,`flagsPanel`,`historyPanel`,`scanPanel`,`registryPanel`,`unmanagedPanel`,`setPanel`].includes(r??``)&&(K.activePanel=r);let i=Number.parseInt(e.get(`historyLimit`)??``,10);Number.isFinite(i)&&i>0&&(K.historyOptions.limit=i);let a=e.get(`historySince`);a&&(K.historyOptions.since=a);let o=e.get(`historyUntil`);o&&(K.historyOptions.until=o),Is()}function As(){let e=new URLSearchParams(window.location.search);K.selectedPartition?e.set(`partition`,K.selectedPartition):e.delete(`partition`),K.activePanel&&K.activePanel!==`overviewPanel`?e.set(`panel`,K.activePanel):e.delete(`panel`),K.selectedSet?e.set(`set`,K.selectedSet):e.delete(`set`),K.historyOptions.limit===10?e.delete(`historyLimit`):e.set(`historyLimit`,String(K.historyOptions.limit)),K.historyOptions.since?e.set(`historySince`,K.historyOptions.since):e.delete(`historySince`),K.historyOptions.until?e.set(`historyUntil`,K.historyOptions.until):e.delete(`historyUntil`);let t=e.toString();window.history.replaceState(null,``,`${window.location.pathname}${t?`?${t}`:``}`)}async function js(e){let t=new URLSearchParams;return t.set(`limit`,String(K.historyOptions.limit)),K.historyOptions.since&&t.set(`since`,K.historyOptions.since),K.historyOptions.until&&t.set(`until`,K.historyOptions.until),v(`/api/partitions/${encodeURIComponent(e)}/history?${t.toString()}`)}async function Ms(e){let t=new Date(Date.now()-360*60*1e3).toISOString();return v(`/api/partitions/${encodeURIComponent(e)}/rollouts?limit=10&since=${encodeURIComponent(t)}`)}async function Ns(e){let t=await v(`/api/rollouts?all=true&partition=${encodeURIComponent(e)}`);return Array.isArray(t?.rollouts)?t.rollouts:[]}async function Ps(e){return v(`/api/flags?partition=${encodeURIComponent(e)}`)}async function Fs(e=!1){if(!K.selectedPartition){K.flags=null,K.flagsLoading=!1,K.flagsError=``,yc();return}if(K.flagsLoading)return;if(!e&&K.flags){yc();return}let t=K.selectedPartition,n=++Go;K.flagsLoading=!0,K.flagsError=``,yc();try{let e=await Ps(t);if(n!==Go||K.selectedPartition!==t)return;K.flags=e}catch(e){if(n!==Go||K.selectedPartition!==t)return;K.flags=null,K.flagsError=e?.message??`Failed to load feature flags.`}finally{n===Go&&(K.flagsLoading=!1,yc(),X())}}function Is(){let e=document.getElementById(`historyLimit`);e&&(e.value=String(K.historyOptions.limit));let t=document.getElementById(`historySince`);t&&(t.value=xe(K.historyOptions.since));let n=document.getElementById(`historyUntil`);n&&(n.value=xe(K.historyOptions.until))}function Ls(){let e=document.getElementById(`historyLimit`),t=Number.parseInt(e?.value??``,10);K.historyOptions.limit=Number.isFinite(t)&&t>0?t:10;let n=document.getElementById(`historySince`);K.historyOptions.since=Se(n?.value??``);let r=document.getElementById(`historyUntil`);K.historyOptions.until=Se(r?.value??``)}async function Rs(){if(Ls(),As(),!K.selectedPartition){Y();return}await Bs(!0)}async function zs(){K.historyOptions={limit:10,since:``,until:``},Is(),await Rs()}async function Bs(e=!1){if(!K.selectedPartition){K.history=null,K.historyLoading=!1,K.historyError=``,Y(),X();return}if(K.historyLoading)return;if(!e&&K.history){Y(),X();return}let t=K.selectedPartition,n=++Uo;K.historyLoading=!0,K.historyError=``,Y(),X();try{let e=await js(t);if(n!==Uo||K.selectedPartition!==t)return;K.history=e}catch(e){if(n!==Uo||K.selectedPartition!==t)return;throw K.history=null,K.historyError=e?.message??`Failed to load history.`,e}finally{n===Uo&&(K.historyLoading=!1,Y(),X())}}async function Vs(e=!1){if(!K.selectedPartition){K.rollouts=null,K.rolloutsLoading=!1,K.rolloutsError=``,K.rolloutExecutions=[],K.rolloutExecutionsLoading=!1,K.rolloutExecutionsError=``,vc(),X();return}if(K.rolloutsLoading)return;if(!e&&K.rollouts){vc(),X();return}let t=K.selectedPartition,n=++Wo;K.rolloutsLoading=!0,K.rolloutsError=``,K.rolloutExecutionsLoading=!0,K.rolloutExecutionsError=``,vc(),X();try{let[e,r]=await Promise.allSettled([Ms(t),Ns(t)]);if(n!==Wo||K.selectedPartition!==t)return;e.status===`fulfilled`?K.rollouts=e.value:(K.rollouts=null,K.rolloutsError=e.reason?.message??`Failed to load rollout history.`),r.status===`fulfilled`?K.rolloutExecutions=r.value:(K.rolloutExecutions=[],K.rolloutExecutionsError=r.reason?.message??`Failed to load active rollouts.`)}finally{n===Wo&&(K.rolloutsLoading=!1,K.rolloutExecutionsLoading=!1,vc(),X())}}function Hs(){let e=K.overview?.summary??{};ve(`summaryPartitions`,e.partitions??0),ve(`summaryIntents`,e.intents??0),ve(`summaryAssets`,e.assets??0),ve(`summaryStable`,e.healthyAssets??e.servicesHealthy??0),ve(`summaryAttention`,e.attentionAssets??e.servicesAttention??0),ve(`summaryFailed`,e.failingAssets??e.failedIntents??0);let t=document.getElementById(`overviewHealthLine`);t&&(t.innerHTML=`<strong>${e.partitions??0} applications</strong>
      <span class="sep">·</span><span><span class="status-dot status-dot-healthy"></span> ${e.healthyAssets??0} healthy</span>
      <span><span class="status-dot status-dot-attention"></span> ${e.attentionAssets??0} attention</span>
      <span><span class="status-dot status-dot-failing"></span> ${e.failingAssets??0} failing</span>
      <span class="right">${e.assets??0} assets across ${e.intents??0} intents</span>`)}function Us(){let e=K.activePanel===`overviewPanel`&&!K.selectedPartition;so(),e?Gs():Ws()}function Ws(){let e=document.getElementById(`appGrid`);e&&(e.className=`grid grid-cols-[repeat(auto-fill,minmax(230px,1fr))] gap-2.5`,e.innerHTML=``)}function Gs(){let e=document.getElementById(`appGrid`);if(!e)return;let t=(document.getElementById(`appGridSearch`)?.value??``).trim().toLowerCase(),n=(K.overview?.partitions??[]).filter(e=>t?`${e.name} ${Object.values(e.labels??{}).join(` `)}`.toLowerCase().includes(t):!0),r=n.slice(0,12);if(!r.length){e.className=`grid grid-cols-[repeat(auto-fill,minmax(230px,1fr))] gap-2.5 empty-state text-sm text-text-muted`,e.textContent=K.overview?`No partitions match the filter.`:`Loading partitions…`;return}if(e.className=`grid grid-cols-[repeat(auto-fill,minmax(230px,1fr))] gap-2.5`,e.innerHTML=r.map(e=>{let t=e.name===K.selectedPartition,n=bl(e.labels??{});return`
      <button class="app-tile ${t?`active`:``}" data-partition="${b(e.name)}" data-health="${b(e.health??`neutral`)}">
        <div class="app-tile-body">
          <div class="app-tile-name">${y(e.name)}</div>
          ${(e.errors??[]).length?`<div class="app-tile-error" title="${b((e.errors??[]).join(`
`))}"><span class="badge badge-failing">Error</span><span>${y(e.errors[0])}</span></div>`:``}
          ${e.originLabel?`<div class="app-tile-origin"><span class="origin-pill origin-${b(e.origin??`native`)}" title="${b(e.originDetail??``)}">${y(e.originLabel)}</span></div>`:``}
          ${n.length?`<div class="app-tile-labels">${n.map(e=>`<span class="app-tile-label">${y(e)}</span>`).join(``)}</div>`:``}
          ${(e.rolloutStrategies??[]).length?`<div class="app-tile-rollout">${(e.rolloutStrategies??[]).map(e=>wc(e)).join(``)}</div>`:``}
          <div class="app-tile-status-row">
            <span class="status-row">
              <span class="status-dot status-dot-${b(e.health??`neutral`)}"></span>
              <span>${y(e.displayStatus??x(e.health??`neutral`))}</span>
            </span>
          </div>
          <div class="app-tile-meta">
            <span class="app-tile-meta-item">${e.intentCount??0} intents</span>
            <span class="app-tile-meta-item">${e.assetCount??0} assets</span>
            <span class="app-tile-meta-item">${e.healthyAssets??e.servicesHealthy??0} healthy</span>
          </div>
        </div>
      </button>
    `}).join(``),n.length>r.length){let t=document.createElement(`div`);t.className=`app-grid-hint`,t.textContent=`Showing ${r.length} of ${n.length} partitions. Use the set tree or search to narrow the list.`,e.appendChild(t)}e.querySelectorAll(`[data-partition]`).forEach(e=>{e.addEventListener(`click`,()=>Os(e.dataset.partition).catch($))})}function Ks(e,t){if(t&&t.trim())return t.trim();let n=(e||``).toLowerCase();return n.includes(`capacity poolset`)&&n.includes(`not found`)?`Seed or create the referenced Atlas CapacityPoolSet (for the chart: atlas.defaultPoolSet.enabled=true or run seed-atlas-default-poolset.sh), mirror /atlas/v1 to this Guardian store or set ATLAS_URL/ATLAS_TOKEN on guardiand, then reconcile the partition.`:n.includes(`has no enabled pool`)?`Enable at least one Kubernetes CapacityPool in the referenced CapacityPoolSet, or remove defaults.capacity from the partition.`:n.includes(`guardian_atlas_pools_enabled`)?`Set GUARDIAN_ATLAS_POOLS_ENABLED=true on guardiand (the Helm chart sets this when atlas.enabled=true), then restart guardiand.`:n.includes(`conflicts with defaults.targetpusher`)?`Remove defaults.targetPusher from the partition config, or add the atlas.strata.io/allow-capacity-override=true label to opt into a static target.`:n.includes(`load atlas capacity pool set`)?`Check ATLAS_URL/ATLAS_TOKEN and MonoFS connectivity from guardiand to the Atlas state store, then reconcile again.`:`Review the compiler message below, fix the referenced partition config or intent/payload manifest, then re-push and reconcile the partition.`}function qs(e){let t=String(e?.compilerError??``).trim();if(!t)return``;let n=Ks(t,e?.compilerHint);return`
    <div class="compiler-diagnostic" role="alert">
      <div class="compiler-diagnostic-message"><span class="badge badge-failing">Compiler error</span><span class="compiler-diagnostic-text">${y(t)}</span></div>
      <div class="compiler-diagnostic-action"><strong>Action:</strong> ${y(n)}</div>
    </div>
  `}function Js(e,t){for(let[n,r]of[[`intentCards`,e],[`serviceHealthCards`,t]]){let e=document.getElementById(n);e&&(e.className=`empty-state text-sm text-text-muted`,e.textContent=r)}}function Ys(){let e=K.detail,t=document.getElementById(`heroContent`);if(Xs(),!t)return;if(K.activePanel!==`overviewPanel`){X();return}if(!e){t.className=`loading-state text-sm text-text-muted`,t.textContent=K.selectedPartition?`Loading ${K.selectedPartition}…`:`Select a partition to inspect its current shape.`,ec(),$s(!1),Js(K.selectedPartition?`Loading intents…`:`Select a partition to inspect intent blueprints.`,K.selectedPartition?`Loading services…`:`Select a partition to inspect service health.`),X();return}$s(!0);let n=e.health??{},r={...e.partition?.manifest?.metadata?.labels??{},...e.partition?.manifest?.spec?.labels??{}};t.className=``,t.innerHTML=`
    <div class="hero-grid">
      <div class="hero-main">
        <div class="pill-row mb-2">
          ${Z(n.status,n.displayStatus)}
          ${r.role?`<span class="pill">${y(r.role)}</span>`:``}
          ${r.component?`<span class="pill">${y(r.component)}</span>`:``}
          ${r.stack?`<span class="pill">${y(r.stack)}</span>`:``}
          <span class="pill">${y(e.partition.manifest.spec?.deletionPolicy??`orphan`)} deletion</span>
          <span class="pill">${y(e.partition.manifest.spec?.reconciliation?.mode??`manual`)} reconcile</span>
          ${e.compilerError?`<span class="badge badge-failing" title="${b(e.compilerError)}">Compiler error</span>`:``}
        </div>
        <h2>${y(e.partition.manifest.metadata.name)}</h2>
        <p>${y(n.summary??`Partition summary unavailable.`)}</p>
        ${qs(e)}
        ${n.status===`pending`?yl(e):``}
        <div class="pill-row mt-2">
          ${r.endpoint?`<span class="pill">${y(r.endpoint)}</span>`:``}
          ${r.topology?`<span class="pill">${y(r.topology)}</span>`:``}
          ${r.managedBy?`<span class="pill">${y(r.managedBy)}</span>`:``}
          ${(e.partition.state?.errors??[]).map(e=>`<span class="pill">${y(e)}</span>`).join(``)}
        </div>
      </div>
      ${Qs(`Healthy`,n.healthy??0)}
      ${Qs(`Attention`,(n.attention??0)+(n.pending??0))}
      ${Qs(`Failing`,n.failing??0)}
    </div>
  `,tc(),oc(),pc(),X()}function Xs(){let e=document.getElementById(`assignmentCard`),t=document.getElementById(`assignmentGrid`),n=document.getElementById(`assignmentBadge`);if(!e||!t)return;let r=K.detail;if(K.activePanel!==`overviewPanel`||!r||!r.assignments){e.classList.add(`hidden`);return}let i=r.assignments,a=Array.isArray(i.repos)?i.repos:[],o=Array.isArray(i.pushers)?i.pushers:[],s=Array.isArray(i.warnings)?i.warnings:[],c=o.some(e=>e.registered===!1),l=s.length>0||a.length===0||c;e.classList.remove(`hidden`),n&&(n.innerHTML=l?`<span class="assignment-warn">Needs attention</span>`:`<span class="assignment-ok">✓ Assignment complete</span>`);let u=a.length?a.map(e=>{if(e.sourceType===`native`)return`
      <div class="assignment-repo assignment-repo-native">
        <div class="assignment-repo-head"><strong>Native platform</strong></div>
        <div class="assignment-meta">No repository required — desired state is native/control-plane.</div>
        <div class="assignment-paths">
          ${Zs(`Partition path`,e.partitionPath??e.monofsPath)}
          ${Zs(`Source path`,e.sourcePath??`native/control-plane`)}
          ${Zs(`MonoFS`,e.monofsPath)}
          ${Zs(`Config`,e.configPath)}
        </div>
        ${e.repoPathHint?`<div class="assignment-meta">${y(e.repoPathHint)}</div>`:``}
      </div>`;let t=String(e.source??``).trim(),n=String(e.branch??`main`).trim()||`main`,r=String(e.commit??`unknown`).trim()||`unknown`,i=e.lastSyncedAt?S(e.lastSyncedAt):`never`,a=String(e.binding?.selector??``).trim();return`
      <div class="assignment-repo">
        <div class="assignment-repo-head">
          <strong>${y(e.name??`repository`)}</strong>
          ${t?`<a class="btn-secondary" style="padding:2px 8px;font-size: 12px;" href="${b(t)}" target="_blank" rel="noreferrer">Open repo ↗</a>`:``}
        </div>
        <div class="assignment-meta">branch ${y(n)} · commit ${y(r)} · last ingest ${y(i)}</div>
        ${a?`<div class="assignment-meta">binding selector ${y(a)}</div>`:``}
        <div class="assignment-paths">
          ${Zs(`Partition path`,e.partitionPath??e.repoPath)}
          ${Zs(`Source path`,e.sourcePath??t)}
          ${Zs(`MonoFS`,e.monofsPath)}
          ${Zs(`Payload`,e.payloadPath)}
          ${Zs(`Config`,e.configPath)}
        </div>
        ${e.repoPathHint?`<div class="assignment-meta">${y(e.repoPathHint)}</div>`:``}
        ${e.lastSyncError?`<div class="assignment-warning">${y(e.lastSyncError)}</div>`:``}
      </div>`}).join(``):`
    <div class="assignment-warning">
      No source is assigned to this partition.
      <button class="btn-secondary" style="padding:2px 8px;font-size: 12px;" data-assignment-action="connections">Bind repo</button>
    </div>`,d=o.length?o.map(e=>{let t=e.registered!==!1,n=Array.isArray(e.intents)?e.intents:[];return`
      <div class="assignment-target">
        <span class="status-dot status-dot-${t?`healthy`:`failing`}"></span>
        <div>
          <strong>${y(e.name??`pusher`)}</strong>
          <div class="meta">${e.account?`account ${y(e.account)} · `:``}${y(e.region??`region unknown`)}${t?``:` · not registered`}</div>
        </div>
        <span class="right">${n.map(e=>`<span class="assignment-chip">${y(e)}</span>`).join(``)}</span>
      </div>`}).join(``):`<div class="assignment-empty">No target pusher found for this partition.</div>`,f=s.length?`
    <div class="assignment-warnings">
      ${s.map(e=>`<div class="item">⚠ ${y(e)}</div>`).join(``)}
    </div>`:``;t.innerHTML=`
    <div class="assignment-block">
      <div class="assignment-block-head">
        <span class="assignment-title">Source</span>
        <span class="right"><button class="btn-secondary" style="padding:2px 8px;font-size: 12px;" data-assignment-action="connections">Manage in Connections</button></span>
      </div>
      ${u}
    </div>
    <div class="assignment-block">
      <div class="assignment-block-head">
        <span class="assignment-title">Targets</span>
        <span class="assignment-chip">${o.length} pusher${o.length===1?``:`s`}</span>
      </div>
      ${d}
    </div>
    ${f}`}function Zs(e,t){let n=String(t??``).trim();return n?`<div class="assignment-path-row"><span class="label">${y(e)}</span><code>${y(n)}</code><button class="copy" data-copy="${b(n)}">copy</button></div>`:``}function Qs(e,t){return`
    <div class="stat-card rounded-lg border border-border">
      <div class="stat-label">${y(e)}</div>
      <div class="stat-value">${t}</div>
    </div>
  `}function $s(e){for(let t of[`intentMapCard`,`serviceHealthCard`,`recentEventsCard`]){let n=document.getElementById(t);n&&(n.style.display=e?``:`none`)}}function ec(){let e=document.getElementById(`attentionAssetsList`);if(!e)return;let t=(K.overview?.partitions??[]).filter(e=>{let t=String(e.health??``).toLowerCase();return t!==`healthy`&&t!==`observed`}).slice(0,12);if(!t.length){e.className=`empty-state text-sm text-text-muted`,e.textContent=`Nothing needs attention right now.`;return}e.className=`attention-asset-list`,e.innerHTML=t.map(e=>`
    <article class="attention-asset-card attention-asset-card-${b(e.health??`attention`)}">
      <div class="attention-asset-card-header">
        <div>
          <h3>${y(e.name)}</h3>
          <div class="muted">${y(e.displayStatus??x(e.health??`attention`))} · ${e.intentCount??0} intents · ${e.assetCount??0} assets</div>
        </div>
        <button class="btn-secondary" data-global-partition="${b(e.name)}">Open →</button>
      </div>
      ${e.summary?`<p class="muted mt-1">${y(e.summary)}</p>`:``}
    </article>
  `).join(``),e.querySelectorAll(`[data-global-partition]`).forEach(e=>{e.addEventListener(`click`,()=>Os(e.dataset.globalPartition).catch($))})}function tc(){let e=document.getElementById(`attentionAssetsList`);if(!e)return;let t=nc(),n=rc();if(!t.length&&!n.length){e.className=`empty-state text-sm text-text-muted`,e.textContent=`No assets need attention right now.`;return}e.className=`attention-asset-list`,e.innerHTML=t.map(({intent:e,asset:t})=>{let n=ic(t);return`
    <article class="attention-asset-card attention-asset-card-${b(t.health)}">
      <div class="attention-asset-card-header">
        <div>
          <h3>${y(t.name)}</h3>
          <div class="muted">${y(e.name)} · ${y(Kl(t.type))}</div>
        </div>
        ${Z(t.health,t.displayStatus,`${e.name} / ${t.name}`,t.summary,`asset:${K.selectedPartition}:${e.name}:${t.name}`)}
      </div>
      <p class="muted mt-1">${y(n)}</p>
      <div class="pill-row mt-2">
        <span class="pill">${y(e.targetSummary??`Unassigned`)}</span>
        ${(t.quickFacts??[]).slice(0,3).map(e=>`<span class="${e.label===`Release`?`pill pill-release`:`pill`}">${y(`${e.label}: ${e.value}`)}</span>`).join(``)}
      </div>
    </article>
  `}).join(``)+(n.length?`
    <div class="progressing-asset-list mt-2">
      <div class="progressing-assets-header">Progressing — awaiting first reconcile (${n.length})</div>
      ${n.map(({intent:e,asset:t})=>{let n=ic(t);return`
        <div class="progressing-asset-item">
          <div>
            <div>${y(t.name)}</div>
            <div class="muted">${y(e.name)} · ${y(Kl(t.type))}${n?` · ${y(n)}`:``}</div>
          </div>
          ${Z(t.health,t.displayStatus,`${e.name} / ${t.name}`,t.summary,`asset:${K.selectedPartition}:${e.name}:${t.name}`)}
        </div>
      `}).join(``)}
    </div>
  `:``)}function nc(){return(K.detail?.intents??[]).flatMap(e=>(e.assets??[]).map(t=>({intent:e,asset:t}))).filter(({asset:e})=>e?.health===`failing`||e?.health===`attention`||e?.health===`drifted`||e?.health===`drifted-locked`).sort((e,t)=>{let n=ac(e.asset.health)-ac(t.asset.health);return n===0?e.intent.name===t.intent.name?e.asset.name.localeCompare(t.asset.name):e.intent.name.localeCompare(t.intent.name):n})}function rc(){return(K.detail?.intents??[]).flatMap(e=>(e.assets??[]).map(t=>({intent:e,asset:t}))).filter(({asset:e})=>e?.health===`pending`).sort((e,t)=>e.intent.name===t.intent.name?e.asset.name.localeCompare(t.asset.name):e.intent.name.localeCompare(t.intent.name))}function ic(e){let t=String(e?.summary??``).trim(),n=String(e?.observedHealth?.summary??``).trim(),r=String(e?.status??``);return(r===`Drifted`||r===`DriftedLocked`)&&n?t.includes(n)?t:t?`${t}: ${n}`:n:t}function ac(e){return e===`failing`?0:e===`drifted-locked`?1:e===`drifted`?2:e===`attention`?3:4}function oc(){let e=document.getElementById(`intentCards`);if(!e)return;let t=K.detail?.intents??[];if(!t.length){e.className=`empty-state text-sm text-text-muted`,e.textContent=`No intents defined for this partition yet.`;return}e.className=`intent-stack`,e.innerHTML=t.map(e=>{let t=Xl(e.assets??[]),n=[...new Set((e.manifest?.spec?.assets??[]).filter(e=>e?.rollout).map(e=>String(e.rollout.strategy??``).trim()).filter(Boolean))],r=new Map((e.manifest?.spec?.assets??[]).map(e=>[e.name,e])),i=K.activityDrawer.intentName===e.name,a=Zl(e.assets??[]).map(t=>`
      <section class="intent-asset-group">
        <div class="intent-asset-group-title">
          <span class="intent-lane-group-dot" style="background:${Yl(t.category)}"></span>
          <span>${y(t.category)} · ${t.assets.length}</span>
        </div>
        <div class="asset-grid">
          ${t.assets.map(t=>{let n=ic(t),i=sc(e.name,t.name),a=K.expandedAssetKey===i,o=Gl(t.type),s=String(t.type??``).toLowerCase()===`probe`,c=r.get(t.name)?.rollout,l=s?`Journey steps`:`Manifest details`,u=s?`Show journey steps and expected results`:`Show image, mounts, outputs, and manifest details`,d=`asset-detail-${cc(i)}`,f=[...t.quickFacts??[]].sort((e,t)=>e.label===`Release`?-1:+(t.label===`Release`)).map(e=>`<span class="fact${Ml(e.label)}" title="${b(Nl(e.label))}">${y(e.label)}: ${y(e.value)}</span>`).join(``),p=a?Hl(t,{limit:2**53-1,truncateAt:160}):``,m=a?Wl(t.outputs??{},[],{limit:2**53-1,truncateAt:160}):``,h=a?(t.references??[]).map(e=>`<span class="fact">${y(e)}</span>`).join(``):``,g=a&&(t.dependsOn??[]).length?(t.dependsOn??[]).map(e=>`<span class="fact">${y(e)}</span>`).join(``):``;return`
              <article
                class="asset-chip asset-chip-${b(t.health??`neutral`)}${a?` asset-chip-expanded`:``}"
                data-asset-toggle="${b(i)}"
                data-asset-card="${b(cc(i))}"
                role="button"
                tabindex="0"
                aria-expanded="${a?`true`:`false`}"
                aria-controls="${b(d)}"
              >
                <div class="asset-chip-top">
                  <div>
                    <div class="asset-chip-title">${y(t.name)}</div>
                    <div class="asset-chip-type-row">
                      <span class="asset-chip-type">${y(Kl(t.type))}</span>
                      <span class="asset-chip-category">${y(o)}</span>
                      ${c?wc(String(c.strategy??``)):``}
                      ${t.originLabel?`<span class="asset-origin asset-origin-${b(t.origin??`native`)}" title="${b(t.template?`${t.originLabel} · ${t.template}`:t.originLabel)}">${y(t.originLabel)}</span>`:``}
                    </div>
                  </div>
                  ${Z(t.health,t.displayStatus,`${e.name} / ${t.name}`,t.summary,`asset:${K.selectedPartition}:${e.name}:${t.name}`)}
                </div>
                ${n?`<div class="muted mt-1">${y(n)}</div>`:``}
                ${f?`<div class="fact-row">${f}</div>`:``}
                <div class="asset-chip-toggle-row">
                  <span class="asset-chip-toggle-copy">${a?`Hide full asset details`:u}</span>
                  <span class="asset-chip-toggle-indicator" aria-hidden="true">${a?`−`:`+`}</span>
                </div>
                ${a?`
                  <div class="asset-chip-details" id="${b(d)}">
                    ${g?`<div class="asset-chip-detail-block"><div class="asset-chip-detail-heading">Depends on</div><div class="fact-row">${g}</div></div>`:``}
                    ${p?`<div class="asset-chip-detail-block"><div class="asset-chip-detail-heading">${l}</div>${p}</div>`:``}
                    ${m?`<div class="asset-chip-detail-block"><div class="asset-chip-detail-heading">Outputs</div><div class="fact-row">${m}</div></div>`:``}
                    ${h?`<div class="asset-chip-detail-block"><div class="asset-chip-detail-heading">Output refs</div><div class="fact-row">${h}</div></div>`:``}
                  </div>
                `:``}
              </article>
            `}).join(``)}
        </div>
      </section>
    `).join(``);return`
      <article class="intent-card">
        <div class="intent-card-header">
          <div>
            <h3>${y(e.name)}</h3>
            <div class="muted">${y(e.summary??``)}</div>
            <div class="pill-row mt-2">
              ${e.originLabel?`<span class="pill origin-pill origin-${b(e.origin??`native`)}" title="${b(e.originDetail??``)}">${y(e.originLabel)}</span>`:``}
              ${Z(e.health,e.displayStatus,`${e.name} intent`,e.summary,`intent:${K.selectedPartition}:${e.name}`)}
              ${(()=>{let t=pl(e);return Z(t.status,t.label,`${e.name} snapshot freshness`,t.detail,`intent-freshness:${K.selectedPartition}:${e.name}`)})()}
              ${e.lastDeployment?.createdAt?(()=>{let t=new Date(e.lastDeployment.createdAt).getTime(),n=Number.isFinite(t)?Date.now()-t:null,r=n!==null&&n>=0?`Applied ${fl(n)}`:`Applied ${S(e.lastDeployment.createdAt)}`;return`<span class="pill" title="${b(`Last deployment: ${S(e.lastDeployment.createdAt)}`)}">${y(r)}</span>`})():``}
              <span class="pill">${y(e.targetSummary??`Unassigned`)}</span>
              ${(e.joined??[]).map(e=>`<span class="pill">joins ${y(e)}</span>`).join(``)}
              ${t.map(e=>`<span class="pill">${y(`${e.category} ${e.count}`)}</span>`).join(``)}
              ${n.map(e=>wc(e)).join(``)}
              ${e.locked?`<span class="pill">locked</span>`:``}
              <button class="activity-btn ${i?`active`:``}" type="button" data-activity-intent="${b(e.name)}">&#9685;</button>
            </div>
          </div>
        </div>
        ${i?fc():``}
        ${a}
      </article>
    `}).join(``),e.querySelectorAll(`[data-activity-intent]`).forEach(e=>{e.addEventListener(`click`,()=>dc(e.dataset.activityIntent).catch($))}),e.querySelectorAll(`[data-asset-toggle]`).forEach(e=>{e.addEventListener(`click`,()=>lc(e.dataset.assetToggle??``)),e.addEventListener(`keydown`,t=>{t.key!==`Enter`&&t.key!==` `||(t.preventDefault(),lc(e.dataset.assetToggle??``))})})}function sc(e,t){return`${e}::${t}`}function cc(e){return e.replace(/[^a-zA-Z0-9_-]+/g,`-`)}function lc(e){e&&(K.expandedAssetKey=K.expandedAssetKey===e?``:e,oc())}function uc(e){if(!e)return;K.expandedAssetKey=e,oc();let t=cc(e);requestAnimationFrame(()=>{document.querySelector(`[data-asset-card="${t}"]`)?.scrollIntoView({behavior:`smooth`,block:`center`,inline:`nearest`})})}async function dc(e){if(K.activityDrawer.intentName===e){K.activityDrawer={intentName:``,data:null,loading:!1,error:``},oc();return}K.activityDrawer={intentName:e,data:null,loading:!0,error:``},oc();try{let t=K.selectedPartition;K.activityDrawer={intentName:e,data:await v(`/api/partitions/${encodeURIComponent(t)}/intents/${encodeURIComponent(e)}/activity`),loading:!1,error:``}}catch(t){K.activityDrawer={intentName:e,data:null,loading:!1,error:t.message??`Failed to load activity`}}oc()}function fc(){let{data:e,loading:t,error:n}=K.activityDrawer;if(t)return`<div class="activity-drawer"><div class="activity-loading">Loading activity…</div></div>`;if(n)return`<div class="activity-drawer"><div class="activity-error">${y(n)}</div></div>`;if(!e)return`<div class="activity-drawer"><div class="activity-loading">No activity data.</div></div>`;let r=e.timestamps??{},i=[{label:`Queued`,value:r.lastQueuedAt},{label:`Check`,value:r.lastCheckAt},{label:`Diff`,value:r.lastDiffAt},{label:`Apply`,value:r.lastApplyAt}].filter(e=>e.value&&e.value!==`0001-01-01T00:00:00Z`),a=e.logs??[],o=e.drift,s=r.lastQueuedAt?Date.now()-new Date(r.lastQueuedAt).getTime():null,c=s!==null&&s>0?fl(s):null,l=``;return e.taskTimedOut?l=`
      <div class="activity-task-status activity-task-stale">
        <span class="activity-task-status-icon">⚠</span>
        <div>
          <strong>Task appears stuck</strong>
          <div class="activity-task-status-detail">Queued ${c??`a while`} ago. The worker may be down or the task lost. Check pusher logs for errors.</div>
        </div>
      </div>`:e.taskActive&&(l=`
      <div class="activity-task-status activity-task-running">
        <span class="activity-task-status-icon">◌</span>
        <div>
          <strong>Task in progress</strong>
          <div class="activity-task-status-detail">Running for ${c??`unknown duration`}. ${e.lastOp?`Current op: ${y(e.lastOp)}`:``}</div>
        </div>
      </div>`),`
    <div class="activity-drawer">
      <div class="activity-header">
        <span class="activity-header-title">Activity log</span>
        ${e.lastOp?`<span class="activity-op-badge">last op: ${y(e.lastOp)}</span>`:``}
        ${e.lastTaskID?`<span class="activity-task-id">${y(e.lastTaskID.slice(0,16))}…</span>`:``}
      </div>
      ${l}
      ${i.length?`
        <div class="activity-timestamps">
          ${i.map(e=>`<span class="activity-ts-item"><span class="activity-ts-label">${y(e.label)}</span> ${S(e.value)}</span>`).join(``)}
        </div>`:``}
      ${e.lastError?`<div class="activity-error-row"><span class="activity-error-label">Error:</span> ${y(e.lastError)}</div>`:``}
      ${o?`<div class="activity-drift">
        <span class="activity-drift-label">Drift:</span> ${y(o.summary??o.status??``)}
        ${(o.changedAssets??[]).length?`<span class="activity-drift-assets">${o.changedAssets.map(e=>y(e)).join(`, `)}</span>`:``}
      </div>`:``}
      ${a.length?`
        <div class="activity-logs-label">Logs (${a.length})</div>
        <div class="activity-logs">${a.map(e=>{let t=(e.level??`info`).toLowerCase(),n=e.asset?`[${y(e.asset)}] `:``,r=e.timestamp?S(e.timestamp)+` `:``;return`<div class="activity-log-entry ${b(t)}">${r}<span class="activity-log-level">${y(e.level??`info`)}</span> ${n}${y(e.message??``)}</div>`}).join(``)}</div>`:`<div class="activity-no-logs">No logs from last task result.</div>`}
    </div>
  `}function pc(){let e=document.getElementById(`serviceHealthCards`);if(!e)return;let t=K.detail?.health?.services??[];if(!t.length){e.className=`empty-state text-sm text-text-muted`,e.textContent=`No service-like assets to score yet.`;return}let n=t.filter(e=>e.status===`healthy`).length,r=t.filter(e=>e.status===`attention`).length,i=t.filter(e=>e.status===`failing`).length,a=t.filter(e=>e.taskActive).length,o=t.filter(e=>e.taskTimedOut).length;e.className=`service-stack`,e.innerHTML=`
    <div class="service-health-summary">
      <span class="pill">${t.length} services</span>
      ${n?`<span class="pill">stable ${n}</span>`:``}
      ${r?`<span class="pill">attention ${r}</span>`:``}
      ${i?`<span class="pill">failing ${i}</span>`:``}
      ${a?`<span class="pill">reconciling ${a}</span>`:``}
      ${o?`<span class="pill">timed out ${o}</span>`:``}
    </div>
    ${t.map(e=>`
    <article class="service-card service-card-${b(e.status??`neutral`)}">
      <div class="service-card-header">
        <div>
          <h3>${y(e.asset)}</h3>
          <div class="muted">${y(e.intent)} · ${y(Kl(e.type))}</div>
        </div>
        ${Z(e.status,e.displayStatus,`${e.intent} / ${e.asset}`,e.summary,`service:${K.selectedPartition}:${e.intent}:${e.asset}`)}
      </div>
      <p class="service-card-note">${y(mc(e))}</p>
      <div class="service-health-meta">
        ${hc(e)}
      </div>
      <div class="service-card-actions">
        <button class="btn-secondary service-card-action" type="button" data-service-focus="${b(sc(e.intent,e.asset))}">Open details</button>
      </div>
    </article>
  `).join(``)}
  `,e.querySelectorAll(`[data-service-focus]`).forEach(e=>{e.addEventListener(`click`,()=>uc(e.dataset.serviceFocus??``))})}function mc(e){if(e.taskTimedOut)return`Last reconcile task timed out. Open details in the intent map for config and outputs.`;if(e.taskActive)return`Reconcile is currently running for this service.`;switch(e.status){case`healthy`:return`Operational summary only. Configuration and ports stay in the intent map.`;case`pending`:return`Waiting for the first successful reconcile.`;case`attention`:return String(e.summary??`Needs attention.`);case`failing`:return String(e.summary??`Service is failing.`);default:return String(e.summary??`Service status unavailable.`)}}function hc(e){let t=[];e.taskActive&&t.push(`reconcile running`),e.taskTimedOut&&t.push(`last task timed out`);let n=S(e.lastUpdatedAt);return n!==`—`&&t.push(`updated ${n}`),t.map(e=>`<span class="service-health-meta-item">${y(e)}</span>`).join(``)}function Y(){let e=document.getElementById(`deploymentTimeline`),t=document.getElementById(`eventTimeline`);if(!e||!t)return;if(!K.selectedPartition){e.className=`empty-state text-sm text-text-muted`,e.textContent=`Select a partition to inspect deployment history.`,t.className=`empty-state text-sm text-text-muted`,t.textContent=`Select a partition to inspect event history.`;return}if(K.historyLoading){e.className=`loading-state text-sm text-text-muted`,e.textContent=`Loading deployment history…`,t.className=`loading-state text-sm text-text-muted`,t.textContent=`Loading event history…`;return}if(K.historyError){e.className=`empty-state text-sm text-text-muted`,e.textContent=K.historyError,t.className=`empty-state text-sm text-text-muted`,t.textContent=K.historyError;return}let n=K.history;if(!n){e.className=`empty-state text-sm text-text-muted`,e.textContent=`Open the History tab to load deployment history.`,t.className=`empty-state text-sm text-text-muted`,t.textContent=`Open the History tab to load event history.`;return}let r=(document.getElementById(`historyFilter`)?.value??``).trim().toLowerCase(),i=(n.deployments??[]).filter(e=>r?`${e.intent} ${e.deploymentRevision} ${(e.assets??[]).map(e=>`${e.asset} ${e.version??``}`).join(` `)}`.toLowerCase().includes(r):!0),a=(n.events??[]).filter(e=>r?`${e.intent??``} ${e.title??``} ${e.message??``}`.toLowerCase().includes(r):!0);e.className=i.length?`timeline-stack`:`empty-state text-sm text-text-muted`,e.innerHTML=i.length?i.map(al).join(``):`No deployment entries match the current filter.`;let o=document.getElementById(`historyGroupToggle`),s=!o||o.checked?rl(a):a;t.className=s.length?`timeline-stack`:`empty-state text-sm text-text-muted`,t.innerHTML=s.length?s.map(il).join(``):`No events match the current filter.`}function gc(e){let t=e.map(e=>new Date(e.createdAt).getTime()).filter(e=>Number.isFinite(e)),n=e.map(e=>ll(e.appliedAt)).filter(e=>e!==null),r=t.length?Math.min(...t):Date.now(),i=Math.max(...t,...n,Date.now()),a=i+Math.max(6e4,Math.floor((i-r||6e4)*.08));return{minTime:r,paddedMaxTime:a,span:Math.max(1,a-r)}}function _c(e,t,n){return Math.min(100,Math.max(0,(e-t)/n*100))}function vc(){let e=document.getElementById(`rolloutsTimeline`);if(!e)return;if(!K.selectedPartition){e.className=`empty-state text-sm text-text-muted`,e.textContent=`Select a partition to inspect rollouts.`;return}let t=Sc(),n=K.rolloutExecutions??[],r=K.rollouts?.rollouts??[],i=[];i.push(Tc(t)),i.push(Oc(n)),K.rolloutsLoading&&!r.length?i.push(`<div class="loading-state text-sm text-text-muted">Loading archived rollouts…</div>`):K.rolloutsError?i.push(`<div class="empty-state text-sm text-text-muted">${y(K.rolloutsError)}</div>`):r.length?i.push(zc(r)):!t.length&&!n.length&&i.push(`<div class="empty-state text-sm text-text-muted">No rollout configuration or archived rollouts were found for this partition yet.</div>`),e.className=`rollout-view`,e.innerHTML=i.join(``),e.querySelectorAll(`[data-rollout-toggle]`).forEach(e=>{e.addEventListener(`click`,t=>{t.preventDefault();let n=e.dataset.rolloutToggle??``;n&&$c(n)})})}function yc(){let e=document.getElementById(`flagsList`),t=document.getElementById(`flagsCount`);if(!e)return;let n=e=>{t&&(t.textContent=String(e))},r=(t,n=`empty-state text-sm text-text-muted`)=>{e.className=n,e.textContent=t};if(!K.selectedPartition){n(0),r(`Select a partition to inspect feature flags.`);return}let i=K.flags,a=Array.isArray(i?.flags)?i.flags:[];if(n(a.length),K.flagsLoading&&!i){r(`Loading feature flags…`,`loading-state text-sm text-text-muted`);return}if(K.flagsError){r(K.flagsError);return}if(!i){r(`Feature flags have not been loaded yet.`);return}if(!i.enabled){r(i.warning||`Feature flags are disabled for this Guardian deployment.`);return}if(!a.length){r(`No feature flags are defined for ${i.tenant??`default`}/${i.partition??K.selectedPartition}.`);return}let o=`<div class="flags-meta">
    <span>tenant <code>${y(String(i.tenant??`default`))}</code></span>
    <span>partition <code>${y(String(i.partition??K.selectedPartition))}</code></span>
    ${i.version?`<span>version <strong>${y(String(i.version))}</strong></span>`:``}
    ${i.generatedAt?`<span>updated ${y(S(String(i.generatedAt)))}</span>`:``}
  </div>`;e.className=`flags-list`,e.innerHTML=o+a.map(e=>xc(e)).join(``)}function bc(e){if(typeof e==`string`)return e;try{return JSON.stringify(e)}catch{return String(e)}}function xc(e){let t=String(e?.key??`—`),n=e?.variants&&typeof e.variants==`object`?Object.entries(e.variants):[],r=Array.isArray(e?.targeting)?e.targeting:[],i=e?.rollout&&typeof e.rollout==`object`?e.rollout:null,a=i?Number(i.percentage??0):0,o=i?.stickiness??{};return`
    <article class="flag-card${e?.killSwitch?` flag-card-killed`:``}">
      <div class="flag-card-head">
        <div class="flag-card-title">
          <code class="flag-key">${y(t)}</code>
          ${e?.description?`<span class="flag-description">${y(String(e.description))}</span>`:``}
        </div>
        <div class="flag-badges">
          ${e?.killSwitch?`<span class="badge badge-failing">kill switch on</span>`:``}
          ${e?.disabled?`<span class="badge badge-neutral">disabled</span>`:``}
          ${i?`<span class="badge badge-pending">rollout ${y(String(a))}%</span>`:``}
          ${r.length?`<span class="badge badge-attention">${r.length} targeting rule${r.length===1?``:`s`}</span>`:``}
          <span class="pill">default <code>${y(String(e?.defaultVariant??`—`))}</code></span>
          ${e?.version===void 0?``:`<span class="pill">v${y(String(e.version))}</span>`}
        </div>
      </div>
      <div class="flag-variants">
        ${n.map(([e,t])=>`<span class="flag-variant"><code>${y(String(e))}</code> = ${y(bc(t))}</span>`).join(``)}
      </div>
      ${i?`<div class="flag-meta">
        <span>rollout variant <code>${y(String(i.variant??`on`))}</code></span>
        <span>stickiness <code>${y(String(o.attribute??`user_id`))}</code></span>
        ${o.salt?`<span>salt <code>${y(String(o.salt))}</code></span>`:``}
        ${e?.onError?`<span>on error <code>${y(String(e.onError))}</code></span>`:``}
      </div>`:``}
      ${r.length?`<div class="flag-targeting">
        ${r.map(e=>`<span class="flag-rule"><code>${y(String(e?.attribute??``))}</code> ${y(String(e?.operator??`in`))} <code>${y((Array.isArray(e?.values)?e.values:[]).join(`, `))}</code>${e?.variant?` → <code>${y(String(e.variant))}</code>`:``}</span>`).join(``)}
      </div>`:``}
    </article>
  `}function Sc(){let e=[];for(let t of K.detail?.intents??[])for(let n of t.manifest?.spec?.assets??[])n?.rollout&&e.push({intent:t.name,asset:n.name,type:n.type,rollout:n.rollout,deployment:t.state?.outputs?.[`${n.name}.id`]??``});return e}function Cc(e){let t=String(e??``).trim().toLowerCase();return t===`bluegreen`?`Blue / Green`:t===`canary`?`Canary`:t===`rolling`?`Rolling`:e?x(e):`Rollout`}function wc(e){return`<span class="rollout-badge rollout-badge-${b(String(e??``).trim().toLowerCase())}">${y(Cc(e))}</span>`}function Tc(e){return e.length?`
    <section class="card rollout-config-section">
      <div class="card-header">
        <div class="flex items-center gap-2 flex-wrap">
          <h2 class="card-title">Rollout strategy &amp; health queries</h2>
          <span class="pill">${e.length}</span>
        </div>
        <p class="muted text-[13px]">Configured progressive-delivery policy for assets in this partition.</p>
      </div>
      <div class="rollout-config-list">
        ${e.map(e=>Ec(e)).join(``)}
      </div>
    </section>
  `:``}function Ec(e){let t=e.rollout??{},n=String(t.strategy??``).trim()||`unknown`,r=t.workload??{},i=String(r.deployment??e.deployment??``).trim()||`workload auto-resolved`,a=Array.isArray(t.analysis?.metrics)?t.analysis.metrics:[],o=t.analysis?.sloGate&&typeof t.analysis.sloGate==`object`?t.analysis.sloGate:null,s=Dc(t);return`
    <article class="rollout-config-card">
      <div class="rollout-config-head">
        <div class="rollout-config-title">
          <span class="rollout-config-intent">${y(e.intent)}</span>
          <span class="rollout-config-asset">${y(e.asset)}</span>
          ${wc(n)}
        </div>
        <span class="pill" title="Rollout-managed Deployment">${y(i)}</span>
      </div>
      <div class="rollout-config-sub">
        ${r.container?`<span>container <code>${y(r.container)}</code></span>`:``}
        ${r.port?`<span>port <code>${y(String(r.port))}</code></span>`:``}
        ${t.analysis?.onMissingData?`<span>missing data: ${y(String(t.analysis.onMissingData))}</span>`:``}
        ${t.analysis?.insufficientSamplesAction?`<span>insufficient: ${y(String(t.analysis.insufficientSamplesAction))}</span>`:``}
      </div>
      ${o?`<div class="rollout-config-sub rollout-gate-config">
        <span>SLO gate <strong>${y(String(o.mode??`observe`))}</strong></span>
        <span>${o.sloId?`SLO <code>${y(String(o.sloId))}</code>`:`partition SLO`}</span>
        ${o.requireSLO?`<span>require SLO</span>`:``}
      </div>`:``}
      ${s?`<div class="rollout-config-stages">${s}</div>`:``}
      <div class="rollout-query-block">
        <div class="rollout-query-heading">Health queries <span class="pill">${a.length}</span></div>
        ${Fc(a)}
      </div>
    </article>
  `}function Dc(e){let t=String(e?.strategy??``).trim().toLowerCase();if(t===`canary`){let t=Array.isArray(e.canary?.steps)?e.canary.steps:[];return t.length?`<div class="rollout-step-rail">${t.map((e,t)=>{let n=e?.pause?.duration?` · ${Lc(Ic(e.pause.duration))}`:e?.pause?.manualApproval?` · approval`:``;return`<span class="rollout-step" title="Step ${t+1}"><strong>${y(String(e.setWeight??`?`))}%</strong>${y(n)}</span>`}).join(``)}</div>`:``}if(t===`bluegreen`){let t=e.blueGreen??{};return`<div class="rollout-config-sub">
      <span>green replicas <code>${y(String(t.greenReplicas??`—`))}</code></span>
      <span>bake <code>${y(String(t.switch?.postSwitchBake??`—`))}</code></span>
      <span>retain <code>${y(String(t.cleanup?.retainBlueFor??`—`))}</code></span>
    </div>`}if(t===`rolling`){let t=e.rolling??{};return`<div class="rollout-config-sub">
      <span>mode <code>${y(String(t.mode??`provider`))}</code></span>
      <span>max surge <code>${y(String(t.maxSurge??`—`))}</code></span>
      <span>max unavailable <code>${y(String(t.maxUnavailable??`—`))}</code></span>
      <span>batch <code>${y(String(t.batchSize??`—`))}</code></span>
    </div>`}return``}function Oc(e){if(!K.rolloutExecutionsLoading&&!K.rolloutExecutionsError&&!e.length)return``;let t=K.rolloutExecutionsLoading&&!e.length?`<div class="loading-state text-sm text-text-muted">Loading automatic rollouts…</div>`:K.rolloutExecutionsError?`<div class="empty-state text-sm text-text-muted">${y(K.rolloutExecutionsError)}</div>`:`<div class="rollout-exec-list">${e.slice(0,12).map(e=>kc(e)).join(``)}</div>`;return`
    <section class="card rollout-exec-section">
      <div class="card-header">
        <div class="flex items-center gap-2 flex-wrap">
          <h2 class="card-title">Automatic rollouts</h2>
          <span class="pill">${e.length}</span>
        </div>
        <p class="muted text-[13px]">Live and recent executions from the rollout controller, with their current stage.</p>
      </div>
      ${t}
    </section>
  `}function kc(e){let t=e?.Spec??{},n=String(e?.Strategy??t?.Strategy??``).trim(),r=String(e?.Phase??``).trim()||`Unknown`,i=r===`Paused`?`Progressing`:r,a=Mc(n),o=Array.isArray(t?.Analysis?.Queries)?t.Analysis.Queries:[],s=String(e?.Reason??``).trim(),c=e?.GateDecision??e?.gateDecision??null,l=Array.isArray(e?.GateHistory)?e.GateHistory:Array.isArray(e?.gateHistory)?e.gateHistory:[],u=!!(e?.GatePaused??e?.gatePaused),d=t?.Analysis?.SLOGate??t?.Analysis?.sloGate??null;return`
    <article class="rollout-exec-card">
      <div class="rollout-exec-head">
        <div class="rollout-exec-title">
          <span class="rollout-exec-intent">${y(String(e?.Intent??`—`))}</span>
          <span class="rollout-exec-asset">${y(String(e?.Asset??`—`))}</span>
          ${wc(n)}
        </div>
        <div class="flex items-center gap-2 flex-wrap">
          ${u?`<span class="rollout-phase-badge rollout-phase-paused">Gate hold</span>`:``}
          ${r===`Paused`?`<span class="rollout-phase-badge rollout-phase-paused">Paused</span>`:``}
          ${r===`RollingBack`||r===`RolledBack`?`<span class="rollout-phase-badge rollout-phase-rollback">${y(r)}</span>`:``}
          <span class="rollout-phase-badge rollout-phase-${y(r.toLowerCase())}">${y(r)}</span>
        </div>
      </div>
      ${Nc(a,i)}
      ${Pc(t,e,r)}
      <div class="rollout-exec-meta">
        <span class="rollout-exec-rev" title="${b(String(e?.FromRevision??``))}">${y(Rc(e?.FromRevision))} → ${y(Rc(e?.ToRevision))}</span>
        ${t?.Workload?.Deployment?`<span>deployment <code>${y(String(t.Workload.Deployment))}</code></span>`:``}
        ${e?.Step===void 0?``:`<span>step <strong>${y(String(e.Step))}</strong></span>`}
        ${e?.RollingUpdated===void 0?``:`<span>wave <strong>${y(String(e.RollingUpdated))}</strong></span>`}
        ${e?.CreatedAt?`<span>${y(S(String(e.CreatedAt)))}</span>`:``}
      </div>
      ${s?`<div class="rollout-exec-reason">${y(s)}</div>`:``}
      ${c?jc(c,l):d?`<div class="rollout-gate-box rollout-gate-pending">SLO gate configured (<code>${y(String(d.Mode??d.mode??`observe`))}</code>) — no decision recorded yet.</div>`:``}
      ${o.length?`<div class="rollout-query-block"><div class="rollout-query-heading">Health queries</div>${Fc(o.map(e=>({name:e.Name,query:e.Query,maxDeviationRatio:e.MaxDeviationRatio,hardCap:e.HardCap,minValue:e.MinValue})))}</div>`:``}
    </article>
  `}function Ac(e){return String(e??``).trim().toLowerCase()}function jc(e,t){let n=Ac(e?.action??e?.Action??`hold`),r=String(e?.state??e?.State??``).trim(),i=String(e?.mode??e?.Mode??`observe`).trim(),a=String(e?.sloId??e?.SLOID??``).trim(),o=String(e?.message??e?.Message??``).trim(),s=!!(e?.enforced??e?.Enforced),c=!!(e?.warning??e?.Warning),l=String(e?.checkedAt??e?.CheckedAt??``).trim(),u=t.length?t.slice(-8).reverse():[];return`
    <div class="rollout-gate-box rollout-gate-${b(n)}">
      <div class="rollout-gate-head">
        <span class="rollout-gate-badge">SLO gate · ${y(n)}${r?` · ${y(r)}`:``}</span>
        <span class="pill">${y(i)}${s?` · enforced`:` · observe`}</span>
        ${c?`<span class="badge badge-attention">warning</span>`:``}
        ${a?`<span class="pill">SLO <code>${y(a)}</code></span>`:``}
        ${l?`<span class="rollout-gate-time">${y(S(l))}</span>`:``}
      </div>
      ${o?`<div class="rollout-gate-message">${y(o)}</div>`:``}
      ${u.length?`<details class="rollout-gate-history">
        <summary>Gate history (${t.length})</summary>
        <div class="rollout-gate-history-list">
          ${u.map(e=>{let t=Ac(e?.action??e?.Action??`hold`),n=String(e?.state??e?.State??``).trim(),r=String(e?.message??e?.Message??``).trim(),i=String(e?.checkedAt??e?.CheckedAt??``).trim();return`<div class="rollout-gate-history-row">
              <span class="rollout-gate-history-action">${y(t)}</span>
              <span>${y(n||`—`)}</span>
              <span class="rollout-gate-history-message">${y(r||`—`)}</span>
              ${i?`<span class="rollout-gate-time">${y(S(i))}</span>`:``}
            </div>`}).join(``)}
        </div>
      </details>`:``}
    </div>
  `}function Mc(e){return String(e).toLowerCase()===`bluegreen`?[{key:`ProvisioningGreen`,label:`Provision green`},{key:`GreenReady`,label:`Green ready`},{key:`PreSwitchAnalysis`,label:`Pre-switch analysis`},{key:`Switching`,label:`Switch`},{key:`Baking`,label:`Bake`},{key:`Promoting`,label:`Promote`},{key:`Retaining`,label:`Retain`},{key:`Completed`,label:`Complete`}]:String(e).toLowerCase()===`rolling`?[{key:`Rolling`,label:`Rolling waves`},{key:`Completed`,label:`Complete`}]:[{key:`Initializing`,label:`Initialize`},{key:`Warmup`,label:`Warmup`},{key:`Progressing`,label:`Weight steps`},{key:`Promoting`,label:`Promote`},{key:`Completed`,label:`Complete`}]}function Nc(e,t){let n=e.findIndex(e=>e.key.toLowerCase()===String(t).toLowerCase());return`<div class="rollout-stage-bar">${e.map((e,t)=>`<span class="rollout-stage ${n<0?``:t<n?`done`:t===n?`active`:``}" title="${b(e.key)}">${y(e.label)}</span>`).join(``)}</div>`}function Pc(e,t,n){let r=Array.isArray(e?.Steps)?e.Steps:[];return r.length?`<div class="rollout-step-rail">${r.map((e,r)=>{let i=t?.Step>r||n===`Promoting`||n===`Completed`,a=n===`Progressing`&&t?.Step===r,o=e?.Pause>0?` · ${Lc(e.Pause)}`:e?.ManualApproval?` · approval`:``;return`<span class="rollout-step ${i?`done`:a?`active`:``}"><strong>${y(String(e.Weight??`?`))}%</strong>${y(o)}</span>`}).join(``)}</div>`:``}function Fc(e){return e.length?`<div class="rollout-query-list">${e.map(e=>{let t=String(e?.name??e?.Name??`query`),n=String(e?.query??e?.Query??``),r=e?.maxDeviationRatio??e?.MaxDeviationRatio,i=e?.hardCap??e?.HardCap,a=e?.minValue??e?.MinValue,o=[r?`max Δ ${r}x`:``,i?`hard cap ${i}`:``,a?`min ${a}`:``].filter(Boolean).join(` · `);return`<div class="rollout-query-row">
      <div class="rollout-query-head">
        <span class="rollout-query-name">${y(t)}</span>
        ${o?`<span class="rollout-query-threshold">${y(o)}</span>`:``}
      </div>
      <code class="rollout-query-expr" title="${b(n)}">${y(be(n,160))}</code>
    </div>`}).join(``)}</div>`:`<div class="rollout-query-empty">No health queries configured — analysis passes immediately.</div>`}function Ic(e){if(typeof e==`number`)return e;let t=String(e??``).trim();if(!t)return 0;let n=t.match(/^(\d+(?:\.\d+)?)(ns|us|µs|ms|s|m|h)$/);return n?Number(n[1])*({ns:1,us:1e3,µs:1e3,ms:1e6,s:1e9,m:6e10,h:36e11}[n[2]]??0):0}function Lc(e){let t=Number(e);if(!Number.isFinite(t)||t<=0)return`—`;let n=t/1e9;if(n<60)return`${Math.round(n)}s`;let r=n/60;return r<60?`${Math.round(r)}m`:`${Math.round(r/60)}h`}function Rc(e){let t=String(e??``).trim();return t?t.length>28?`${t.slice(0,12)}…${t.slice(-10)}`:t:`—`}function zc(e){let{minTime:t,paddedMaxTime:n,span:r}=gc(e),i=new Map;for(let t of e){let e=String(t.intent??``).trim()||`(unknown intent)`,n=i.get(e);n?n.push(t):i.set(e,[t])}let a=Array.from(i.entries()).map(([e,t])=>({intent:e,items:t.slice().sort((e,t)=>new Date(e.createdAt).getTime()-new Date(t.createdAt).getTime())})).sort((e,t)=>{let n=new Date(e.items[e.items.length-1]?.createdAt??0).getTime();return new Date(t.items[t.items.length-1]?.createdAt??0).getTime()-n}),o=_c(Date.now(),t,r),s=Uc(t,n,6),c=e.slice().sort((e,t)=>new Date(t.createdAt).getTime()-new Date(e.createdAt).getTime());return`
    <section class="card rollout-history-section">
      <div class="card-header">
        <h2 class="card-title">Archived rollout timeline</h2>
        <p class="muted text-[13px]">Per-intent deployment history — when each rollout deployed, what changed, and what recovered.</p>
      </div>
      <div class="rollout-timeline-wrap">
        <div class="rollout-axis-header">
          <div class="rollout-axis-label-col"></div>
          <div class="rollout-axis-track-col">
            <div class="rollout-now-line" style="left:${o}%" aria-hidden="true"><span class="rollout-now-label">NOW</span></div>
            <div class="rollout-axis-ticks" role="presentation">
              ${s.map(e=>`<div class="rollout-axis-tick" style="left:${e.left}%"><span>${y(e.label)}</span></div>`).join(``)}
            </div>
          </div>
        </div>
        <div class="rollout-lanes-body">${a.map(e=>Vc(e,t,r)).join(``)}</div>
      </div>
      <div class="rollout-event-stream">
        <div class="rollout-event-stream-header">
          <span class="rollout-event-stream-title">Event stream</span>
          <span class="rollout-event-stream-count">${c.length} event${c.length===1?``:`s`}</span>
        </div>
        <div class="rollout-event-list">${c.map(e=>Bc(e)).join(``)}</div>
      </div>
    </section>
  `}function Bc(e){let t=Xc(e),n=el(e),r=!!K.expandedRolloutKeys[n],i=(e.deploymentRevision??``).slice(0,8),a=e.assets??[],o=t.statusText,s=t.pointClass;e.newIntent?(o=`New intent`,s=`point-new`):e.rollback?(o=`Rollback`,s=`point-rollback`):e.selfHealing?(o=`Self-heal`,s=`point-heal`):e.current?e.healthStatus===`failing`?(o=`Error`,s=`point-failing`):e.healthStatus===`attention`?(o=`Degraded`,s=`point-degraded`):(o=`Deployed`,s=`point-current`):o=`Deployed`;let c=a.filter(e=>e.change&&e.change!==`unchanged`),l=c.length?c.slice(0,3).map(e=>y(e.name)).join(`, `)+(c.length>3?` +${c.length-3}`:``):a.length?`${a.length} asset${a.length===1?``:`s`}`:``;return`
    <div class="rollout-event-row${e.current?` event-row-current`:``}${r?` event-row-expanded`:``}">
      <div class="rollout-event-row-main">
        <div class="rollout-event-dot-col">
          <span class="rollout-event-dot rollout-lane-point ${s}" aria-hidden="true"></span>
          <span class="rollout-event-line" aria-hidden="true"></span>
        </div>
        <div class="rollout-event-body">
          <div class="rollout-event-top">
            <span class="rollout-event-intent">${y(e.intent??`—`)}</span>
            <span class="rollout-event-type rollout-type-${s.replace(`point-`,``)}">${y(o)}</span>
            ${e.current?`<span class="rollout-event-current-badge">current</span>`:``}
          </div>
          <div class="rollout-event-meta">
            <span class="rollout-event-time" title="${b(S(e.createdAt))}">${y(Kc(new Date(e.createdAt).getTime()))}</span>
            <span class="rollout-event-rev" title="${b(e.deploymentRevision??``)}">${y(i)}</span>
            ${e.target?`<span class="rollout-event-target">${y(e.target)}</span>`:``}
            ${l?`<span class="rollout-event-assets">${l}</span>`:``}
          </div>
          ${e.summary?`<div class="rollout-event-summary">${y(e.summary)}</div>`:``}
          ${e.rollback&&e.rollbackTo?`<div class="rollout-event-rollback-note">↩ rolled back to <code>${y(e.rollbackTo.slice(0,8))}</code>${e.rollbackReason?` — ${y(e.rollbackReason)}`:``}</div>`:``}
          ${e.healthSummary&&e.current?`<div class="rollout-event-health-note">${y(e.healthSummary)}</div>`:``}
        </div>
        <button
          class="rollout-event-expand-btn"
          type="button"
          data-rollout-toggle="${b(n)}"
          aria-expanded="${r?`true`:`false`}"
          title="${r?`Hide assets`:`Show ${a.length} asset${a.length===1?``:`s`}`}"
        >${r?`▲`:`▼`}</button>
      </div>
      ${r&&a.length?`
        <div class="rollout-event-assets-detail">
          ${a.map(e=>`
            <div class="rollout-event-asset-row">
              <span class="rollout-event-asset-type">${y(e.type||`Asset`)}</span>
              <span class="rollout-event-asset-name">${y(e.name)}</span>
              <span class="rollout-event-asset-version">${y(e.version?e.version.slice(0,8):i)}</span>
              ${Z(nl(e.change),x(e.change||`updated`),void 0,void 0,void 0,Qc(e.change))}
            </div>
          `).join(``)}
        </div>
      `:``}
    </div>
  `}function Vc(e,t,n){let r=Date.now(),i=e.items.find(e=>e.current)??e.items[e.items.length-1],a=i?Xc(i):null,o=[];for(let i=0;i<e.items.length;i++){let a=e.items[i],s=i===e.items.length-1,c=new Date(a.createdAt).getTime(),l=ul(a.appliedAt),u=s?Math.max(c,r):new Date(e.items[i+1].createdAt).getTime();if(s&&l!==null&&l>c&&l<u){let e=_c(c,t,n),r=Math.max(e+.5,_c(l,t,n)),i=Math.max(.5,r-e);o.push(`<div class="rollout-lane-segment seg-deploying" style="left:${e.toFixed(3)}%;width:${i.toFixed(3)}%" title="Deploying: ${Kc(c)}"></div>`);let s=Math.max(r+.5,_c(u,t,n)),d=Math.max(.5,s-r),f=Xc(a).segmentClass;o.push(`<div class="rollout-lane-segment ${f}" style="left:${r.toFixed(3)}%;width:${d.toFixed(3)}%"></div>`)}else{let r=_c(c,t,n),l=Math.max(r+1,_c(u,t,n)),d=Math.max(1,l-r),f=Xc(s?a:e.items[i+1]);o.push(`<div class="rollout-lane-segment ${f.segmentClass}" style="left:${r.toFixed(3)}%;width:${d.toFixed(3)}%"></div>`)}}let s=e.items.map((r,i)=>{let a=el(r),o=!!K.expandedRolloutKeys[a],s=new Date(r.createdAt).getTime(),c=Math.max(.5,Math.min(99.5,_c(s,t,n))),l=Xc(r),u=(r.deploymentRevision??``).slice(0,7);return`
      <div class="rollout-point-group" style="left:${c.toFixed(3)}%">
        <button
          class="rollout-lane-point ${l.pointClass}${o?` active`:``}"
          type="button"
          data-rollout-toggle="${b(a)}"
          aria-expanded="${o?`true`:`false`}"
          title="${b(`${l.statusText}: ${r.deploymentRevision} — ${S(r.createdAt)}`)}"
        ></button>
        <span class="rollout-point-label" title="${b(r.deploymentRevision??``)}">${y(u)}</span>
        ${r.current&&i===e.items.length-1?`<span class="rollout-point-current-badge">now</span>`:``}
      </div>
    `}),c=Yc(qc(e.items)),l=a?`<span class="rollout-lane-status-chip chip-${a.pointClass.replace(`point-`,``)}" title="${b(a.statusText)}">${y(a.statusText)}</span>`:``;return`
    <div class="rollout-lane-row">
      <div class="rollout-lane-label-col">
        <div class="rollout-lane-intent" title="${b(e.intent)}">${y(e.intent)}</div>
        <div class="rollout-lane-label-meta">
          ${l}
          <span class="rollout-lane-count">${e.items.length}×</span>
        </div>
      </div>
      <div class="rollout-lane-chart-col">
        <div class="rollout-lane-track-wrap">
          <div class="rollout-lane-track"></div>
          <div class="rollout-lane-segments">${o.join(``)}</div>
          <div class="rollout-lane-points">${s.join(``)}</div>
        </div>
        ${c}
        ${e.items.filter(e=>K.expandedRolloutKeys[el(e)]).map(e=>Hc(e)).map(e=>`<div class="rollout-lane-card-wrap">${e}</div>`).join(``)}
      </div>
    </div>
  `}function Hc(e){let t=Xc(e),n=e.assets??[],r=n.length,i=el(e),a=!!K.expandedRolloutKeys[i],o=e.healthText||t.statusText,s=e.healthSummary||``,c=Z(t.statusKey,t.statusText,o,s,void 0,Zc(t.statusText)),l=(e.deploymentRevision??``).slice(0,8),u=e.deploymentRevision??``;return`
    <div class="rollout-detail-card ${t.cardClass}">
      <div class="rollout-detail-header">
        <div class="rollout-card-top">
          <div class="rollout-card-rev" title="${b(u)}">
            <span class="rollout-card-rev-hash">${y(l)}</span>
          </div>
          <div class="rollout-card-status-row">
            ${c}
            ${e.rollbackTo?`<span class="rollout-card-rollback-info" title="Rolled back to this revision">rolled back to <code>${y(e.rollbackTo.slice(0,8))}</code></span>`:``}
          </div>
        </div>

        <div class="rollout-card-meta">
          <span title="${b(S(e.createdAt))}">${y(Kc(new Date(e.createdAt).getTime()))}</span>
          ${e.target?`<span>${y(e.target)}</span>`:``}
          ${e.summary?`<span class="rollout-card-summary-text">${y(e.summary)}</span>`:``}
        </div>

        ${tl(e)}
      </div>

      ${a&&r?`
        <div class="rollout-card-assets">
          ${n.map(t=>`
            <div class="rollout-card-asset">
              <div class="rollout-card-asset-name">${y(t.name)}</div>
              <div class="rollout-card-asset-meta">
                <span>${y(t.type||`Asset`)}</span>
                <span class="rollout-card-asset-version">${y(t.version||e.deploymentRevision)}</span>
                ${Z(nl(t.change),x(t.change||`updated`),void 0,void 0,void 0,Qc(t.change))}
              </div>
            </div>
          `).join(``)}
        </div>
      `:``}

      <button
        class="rollout-card-toggle"
        type="button"
        data-rollout-toggle="${b(i)}"
        aria-expanded="${a?`true`:`false`}"
      >
        <span>${a?`Hide details`:r?`Show ${r} asset${r===1?``:`s`}`:`No assets`}</span>
      </button>
    </div>
  `}function Uc(e,t,n){if(n<=1||t<=e)return[{left:0,label:Wc(e)}];let r=[],i=t-e;for(let t=0;t<n;t++){let a=t/(n-1),o=e+i*a;r.push({left:Number((a*100).toFixed(3)),label:Wc(o)})}return r}function Wc(e){let t=new Date(e);return Number.isNaN(t.getTime())?`—`:`${t.toLocaleDateString(void 0,{month:`short`,day:`numeric`})}, ${t.toLocaleTimeString(void 0,{hour:`2-digit`,minute:`2-digit`,hour12:!1})}`}function Gc(e){let t=new Date(e);return Number.isNaN(t.getTime())?`—`:t.toLocaleTimeString(void 0,{hour:`2-digit`,minute:`2-digit`,hour12:!1})}function Kc(e){let t=new Date(e);return Number.isNaN(t.getTime())?`—`:t.toLocaleDateString(void 0,{month:`short`,day:`numeric`})+` `+t.toLocaleTimeString(void 0,{hour:`2-digit`,minute:`2-digit`,hour12:!1})}function qc(e){let t=[],n=Date.now(),r=36e5,i=e.filter(e=>!!e.rollback);for(let a=0;a<e.length;a++){let o=e[a],s=e[a+1],c=ul(o.createdAt);if(c===null)continue;let l=ul(o.appliedAt),u=s?ul(s.createdAt):null,d=s!=null&&!!s.rollback&&s.rollbackTo===o.deploymentRevision;if(o.rollback){let e=l||Math.min(c+6e4,u||c+6e4);e>c&&t.push({type:`recovering`,label:`Recover`,startMs:c,endMs:e,cssClass:`phase-recovering`,rollout:o});let i=u||(o.current?n:c+6e4),a=o.current?i:Math.min(i,e+r);if(a>e){let n=`healthy`,r=`phase-healthy`;o.healthStatus===`failing`?(n=`failing`,r=`phase-failing`):o.healthStatus===`attention`&&(n=`degraded`,r=`phase-degraded`);let i=o.current&&!s&&a-e>300*1e3;t.push({type:n,label:o.healthStatus===`failing`?`Failed`:o.healthStatus===`attention`?`Degraded`:`Healthy`,startMs:e,endMs:a,cssClass:i?r+` phase-compressed`:r,rollout:o})}continue}if(d){let e=u||c+3e4;t.push({type:`failing`,label:`Failed`,startMs:c,endMs:e,cssClass:`phase-failing`,rollout:o});continue}let f=l||Math.min(c+3e4,u||c+3e4),p=i.find(e=>{let t=ul(e.createdAt);return t!==null&&t>c&&f!==null&&t<f});if(p&&l!==null){let e=ul(p.createdAt),n=2e3;e>c+2e3&&t.push({type:`deploying`,label:`Deploy`,startMs:c,endMs:e,cssClass:`phase-deploying`,rollout:o}),t.push({type:`failing`,label:`Failed`,startMs:e,endMs:e+n,cssClass:`phase-failing`,rollout:o}),t.push({type:`recovering`,label:`Recover`,startMs:e+n,endMs:l,cssClass:`phase-recovering`,rollout:o})}else f>c&&t.push({type:`deploying`,label:`Deploy`,startMs:c,endMs:f,cssClass:`phase-deploying`,rollout:o});let m=u||(o.current?n:c+6e4),h=o.current?m:Math.min(m,f+r);if(h>f){let e=`healthy`,n=`phase-healthy`;o.healthStatus===`failing`?(e=`failing`,n=`phase-failing`):o.healthStatus===`attention`?(e=`degraded`,n=`phase-degraded`):o.selfHealing&&(e=`recovering`,n=`phase-recovering`);let r=o.current&&!s&&h-f>300*1e3;t.push({type:e,label:o.selfHealing?`Recover`:o.healthStatus===`failing`?`Failed`:o.healthStatus===`attention`?`Degraded`:`Healthy`,startMs:f,endMs:h,cssClass:r?n+` phase-compressed`:n,rollout:o})}}return t.sort((e,t)=>e.startMs-t.startMs),t}function Jc(e){if(e<=0)return``;let t=Math.round(e/1e3);if(t<120)return t+`s`;if(t<3600)return Math.round(t/60)+`min`;if(t<86400){let e=Math.floor(t/3600),n=Math.round(t%3600/60);return n>0?e+`h `+n+`min`:e+`h`}let n=Math.floor(t/86400),r=Math.round(t%86400/3600);return n<30?r>0?n+`d `+r+`h`:n+`d`:Math.round(n/30)+`mo`}function Yc(e){if(!e.length)return``;let t=e.map(e=>{let t=(e.endMs-e.startMs)/1e3;return e.type===`healthy`||e.type===`degraded`?Math.min(t,300):Math.max(t,20)}),n=t.reduce((e,t)=>e+t,0);return`
    <div class="rollout-phase-bar">
      ${e.map((r,i)=>{let a=n>0?Math.max(2,t[i]/n*100):100/e.length,o=Jc(r.endMs-r.startMs);return o?`${r.label}${o}`:r.label,`<div class="rollout-phase ${r.cssClass}" style="flex:0 1 ${a}%" title="${b(r.label+`: `+Gc(r.startMs)+` → `+Gc(r.endMs)+(o?` (`+o+`)`:``))}"><span>${y(r.label)}</span>${o?`<span class="rollout-phase-duration">${o}</span>`:``}</div>`}).join(``)}
    </div>
  `}function Xc(e){return e.current?e.rollback?{statusText:`Current (rollback)`,statusKey:`attention`,cardClass:`card-current card-rollback`,segmentClass:`seg-rollback`,pointClass:`point-rollback`}:e.healthStatus===`failing`?{statusText:`Error`,statusKey:`failing`,cardClass:`card-current card-failing`,segmentClass:`seg-failing`,pointClass:`point-failing`}:e.healthStatus===`attention`?{statusText:`Degraded`,statusKey:`attention`,cardClass:`card-current card-degraded`,segmentClass:`seg-degraded`,pointClass:`point-degraded`}:e.healthStatus===`healthy`||e.healthStatus===`ready`?{statusText:`Current`,statusKey:`healthy`,cardClass:`card-current`,segmentClass:`seg-current`,pointClass:`point-current`}:e.newIntent?{statusText:`New intent`,statusKey:`pending`,cardClass:`card-current card-new`,segmentClass:`seg-new`,pointClass:`point-new`}:{statusText:`Current`,statusKey:`healthy`,cardClass:`card-current`,segmentClass:`seg-current`,pointClass:`point-current`}:e.newIntent?{statusText:`New intent`,statusKey:`pending`,cardClass:`card-new`,segmentClass:`seg-new`,pointClass:`point-new`}:e.rollback?{statusText:`Rollback`,statusKey:`attention`,cardClass:`card-rollback`,segmentClass:`seg-rollback`,pointClass:`point-rollback`}:e.selfHealing?{statusText:`Self-heal`,statusKey:`neutral`,cardClass:``,segmentClass:`seg-heal`,pointClass:`point-heal`}:{statusText:`Superseded`,statusKey:`neutral`,cardClass:``,segmentClass:`seg-old`,pointClass:`point-old`}}function Zc(e){switch(e){case`Current`:return`This is the latest successful rollout revision for the intent.`;case`Current (rollback)`:return`The intent was rolled back to this revision after a failed deploy.`;case`Error`:return`The current rollout has failing assets (e.g. ImagePullBackOff, CrashLoopBackOff).`;case`Degraded`:return`The current rollout has assets that are not fully ready.`;case`New intent`:return`The intent appeared for the first time in this rollout.`;case`Self-heal`:return`Guardian reconciled drift and re-applied the desired state without a new intent change.`;case`Rollback`:return`Guardian reverted to a previously known-good deployment revision.`;case`Recover`:return`Guardian is re-deploying after a failed APPLY attempt (auto-heal rollout).`;default:return`An older rollout kept for history; it is no longer the active revision.`}}function Qc(e){switch((e??``).toLowerCase()){case`added`:return`This asset was introduced in this rollout.`;case`removed`:return`This asset was removed in this rollout.`;case`refreshed`:return`Guardian re-applied this asset during self-heal to restore desired state.`;case`updated`:return`This asset definition or effective version changed in this rollout.`;default:return`This asset participated in this rollout.`}}function $c(e){e&&(K.expandedRolloutKeys={...K.expandedRolloutKeys,[e]:!K.expandedRolloutKeys[e]},vc())}function el(e){return`${e.intent??``}::${e.deploymentRevision??``}`}function tl(e){if(!e.rollback)return``;let t=[];e.rollbackTo&&t.push(`Rolled back to revision <code>${y(e.rollbackTo)}</code>`);let n=String(e.rollbackReason??``).trim();return n&&t.push(`Reason: ${y(n)}`),t.length?`<div class="rollout-tl-row"><div class="rollout-tl-rollback-detail">${t.join(` &middot; `)}</div></div>`:``}function nl(e){switch((e??``).toLowerCase()){case`added`:return`pending`;case`removed`:return`attention`;default:return`healthy`}}function rl(e){let t=new Map;for(let n of e){let e=`${n.intent??``}::${n.title}`,r=t.get(e);!r||new Date(n.timestamp)>new Date(r.latest.timestamp)?t.set(e,{latest:n,count:(r?.count??0)+1}):r.count++}return Array.from(t.values()).sort((e,t)=>new Date(t.latest.timestamp).getTime()-new Date(e.latest.timestamp).getTime()).map(e=>({...e.latest,groupCount:e.count}))}function il(e){let t=e.groupCount>1?`<span class="event-count-pill" title="${e.groupCount} occurrences">${e.groupCount}×</span>`:``,n=(e.title??``).toLowerCase().replace(/[^a-z0-9]/g,``),r=(e.message??``).toLowerCase().replace(/[^a-z0-9]/g,``),i=e.message&&r!==n;return`
    <article class="timeline-card">
      <div class="timeline-head">
        <div>
          <span class="event-type-eyebrow">Event type</span>
          <h3>${y(e.title??`Event`)} ${t}</h3>
          ${i?`<div class="muted">${y(e.message)}</div>`:``}
        </div>
        ${Z(e.status,e.displayStatus,e.title??`Event`,e.message??``)}
      </div>
      <div class="timeline-meta">
        <span>${S(e.timestamp)}</span>
        ${e.intent?`<span>${y(e.intent)}</span>`:``}
        ${e.taskID?`<span>${y(e.taskID)}</span>`:``}
        ${e.deploymentRevision?`<span>${y(e.deploymentRevision)}</span>`:``}
      </div>
    </article>
  `}function al(e){return`
    <article class="timeline-card">
      <div class="timeline-head">
        <div>
          <h3>${y(e.intent)}</h3>
          <div class="muted">${y(e.deploymentRevision)}</div>
        </div>
        ${Z(e.status,e.displayStatus)}
      </div>
      <div class="timeline-meta">
        <span>${S(e.createdAt)}</span>
        <span>${y(e.target??`Unassigned`)}</span>
        ${(e.taskIDs??[]).map(e=>`<span>${y(e)}</span>`).join(``)}
      </div>
      <div class="timeline-assets">
        ${(e.assets??[]).map(e=>`
          <div class="timeline-asset">
            <div class="flex justify-between items-start gap-2">
              <div>
                <strong class="text-[13px] text-text-primary">${y(e.asset)}</strong>
                <div class="muted">${y(e.summary??``)}</div>
              </div>
              ${Z(e.status,e.displayStatus)}
            </div>
            <div class="fact-row mt-1">
              ${e.version?`<span class="fact fact-release">Release: ${y(e.version)}</span>`:``}
              ${Object.entries(e.outputs??{}).map(([e,t])=>`<span class="fact">${y(e)}=${y(String(t))}</span>`).join(``)}
            </div>
            <div class="timeline-asset-logs">
              ${(e.logs??[]).map(e=>`<div class="timeline-log">${y(e.level??`info`)} · ${y(e.message??``)}</div>`).join(``)}
            </div>
          </div>
        `).join(``)}
      </div>
    </article>
  `}function ol(){let e=document.getElementById(`topologyCanvas`);if(!e)return;let t=K.detail?.topology;Ve(document.getElementById(`topologyLegend`)),Be({canvas:e,topology:t,zoom:K.topology.zoom,savedPositions:K.topology.nodePositions,selectedNodeId:K.topology.selectedNodeId,filters:{contains:document.getElementById(`showContainEdges`)?.checked??!0,join:document.getElementById(`showJoinEdges`)?.checked??!0,routesTo:document.getElementById(`showSemanticEdges`)?.checked??!0,triggers:document.getElementById(`showSemanticEdges`)?.checked??!0,uses:document.getElementById(`showUsesEdges`)?.checked??!1,logsTo:document.getElementById(`showUsesEdges`)?.checked??!1,network:document.getElementById(`showUsesEdges`)?.checked??!1,dependsOn:document.getElementById(`showAssetEdges`)?.checked??!0,outputRef:document.getElementById(`showOutputEdges`)?.checked??!0},showInfrastructure:document.getElementById(`showInfrastructure`)?.checked??!1,onSelectNode:e=>{K.topology.selectedNodeId=e,sl(),ol()},onDragNode:(e,t)=>{let n=t[e];n&&(K.topology.nodePositions[e]={x:n.x,y:n.y})}}),sl()}function sl(){let e=document.getElementById(`topologyDetails`);if(!e)return;let t=K.detail?.topology;if(!t?.nodes?.length){e.className=`empty-state text-sm text-text-muted`,e.textContent=`Select a node to inspect its status, metadata, and linked details.`;return}let n=new Map(t.nodes.map(e=>[e.id,e])),r=n.get(K.topology.selectedNodeId);if(!r){e.className=`empty-state text-sm text-text-muted`,e.textContent=`Select a node to inspect its status, metadata, and linked details.`;return}let i={contains:document.getElementById(`showContainEdges`)?.checked??!0,join:document.getElementById(`showJoinEdges`)?.checked??!0,routesTo:document.getElementById(`showSemanticEdges`)?.checked??!0,triggers:document.getElementById(`showSemanticEdges`)?.checked??!0,uses:document.getElementById(`showUsesEdges`)?.checked??!1,logsTo:document.getElementById(`showUsesEdges`)?.checked??!1,network:document.getElementById(`showUsesEdges`)?.checked??!1,dependsOn:document.getElementById(`showAssetEdges`)?.checked??!0,outputRef:document.getElementById(`showOutputEdges`)?.checked??!0},a=(t.edges??[]).filter(e=>i[e.kind]!==!1).filter(e=>e.from===r.id||e.to===r.id),o=r.kind===`asset`?Sl(r.intent,r.asset??r.label):null,s=r.kind===`intent`?xl(r.intent??r.label):null,c=o?Hl(o):``,l=Wl(o?.outputs??s?.outputs??{},o?[]:s?.outputHints??[]),u=(o?.references??[]).map(e=>`<span class="fact">${y(e)}</span>`).join(``),d=a.map(e=>{let t=e.from===r.id?e.to:e.from,i=n.get(t);return i?`
      <div class="topology-detail-row">
        <span class="topology-detail-direction">${e.from===r.id?`out`:`in`}</span>
        <span class="topology-detail-name">${y(i.label)}</span>
        <span class="topology-detail-kind">${y(x(e.kind))}</span>
      </div>
    `:``}).join(``);e.className=`topology-detail-card`,e.innerHTML=`
    <div style="--node-accent:${Cl(r)}">
      <div class="topology-detail-header">
        <div class="topology-detail-icon">${y(wl(r))}</div>
        <div>
          <h3>${y(r.label)}</h3>
          <p>${y(Tl(r))}</p>
        </div>
      </div>
      <div class="pill-row mb-2">
        ${Z(r.health??r.status,r.displayStatus??x(r.kind),r.label,r.description,`topology:${K.selectedPartition}:${r.id}`)}
        <span class="pill">${y(x(r.kind))}</span>
        ${r.assetType?`<span class="pill">${y(Kl(r.assetType))}</span>`:``}
      </div>
      <div class="topology-detail-copy">${y(r.description??``)}</div>
      ${Object.keys(r.meta??{}).length?`
        <div class="topology-detail-meta mt-2">
          ${Object.entries(r.meta??{}).map(([e,t])=>`<span class="fact">${y(`${x(e)}: ${t}`)}</span>`).join(``)}
        </div>
      `:``}
      ${c?`<div class="topology-detail-block"><div class="topology-detail-heading">Properties</div>${c}</div>`:``}
      ${l?`<div class="topology-detail-block"><div class="topology-detail-heading">Outputs</div><div class="fact-row">${l}</div></div>`:``}
      ${u?`<div class="topology-detail-block"><div class="topology-detail-heading">Output refs</div><div class="fact-row">${u}</div></div>`:``}
      <div class="topology-detail-block">
        <div class="topology-detail-heading">Linked edges</div>
        ${d?`<div class="topology-detail-list">${d}</div>`:`<div class="muted">No linked edges after current filters.</div>`}
      </div>
    </div>
  `}var cl={overviewPanel:{eyebrow:`Control center`,title:`Overview`},trafficPanel:{eyebrow:`Control center`,title:`Traffic`},setPanel:{eyebrow:`Set`,title:`Set`},registryPanel:{eyebrow:`Control center`,title:`Connections`},unmanagedPanel:{eyebrow:`Control center`,title:`Adopt`},scanPanel:{eyebrow:`Control center`,title:`Adopt`},builderPanel:{eyebrow:`Visual editor`,title:`Build`},runbooksPanel:{eyebrow:`Operations`,title:`Runbooks`},supplyChainPanel:{eyebrow:`Security`,title:`Supply chain`},topologyPanel:{eyebrow:`Deployment graph`,title:`Topology`},rolloutsPanel:{eyebrow:`Release timeline`,title:`Rollouts`},flagsPanel:{eyebrow:`Release controls`,title:`Feature flags`},historyPanel:{eyebrow:`Push timeline`,title:`History`}};function X(){let e=K.activePanel,t=K.detail,n=cl[e]??cl.overviewPanel,r=e===`overviewPanel`,i=!!K.selectedPartition,a=r&&!i,o=(e,t)=>{let n=document.getElementById(e);n&&(n.style.display=t?``:`none`)},s=[`overviewPanel`,`topologyPanel`,`rolloutsPanel`,`flagsPanel`,`historyPanel`].includes(e);o(`appGridSection`,a),o(`setCardsSection`,a),o(`summaryGrid`,!1),o(`selectedPartitionHero`,r&&i),o(`sidebarPartitionSection`,!0);let c=document.getElementById(`overviewHealthLine`);c&&(c.style.display=a?`flex`:`none`);let l=document.getElementById(`partitionTabs`);l&&(l.style.display=s&&i?`flex`:`none`),ve(`pageEyebrow`,n.eyebrow),ve(`pageTitle`,e===`setPanel`?oo():e===`overviewPanel`&&i?K.selectedPartition:n.title);let u=`Monitor partitions, inspect topology, and review history.`,d=``;if(e===`overviewPanel`&&t){u=`${t.partition.manifest.spec?.deletionPolicy??`orphan`} policy · ${t.partition.manifest.spec?.reconciliation?.mode??`manual`} reconcile · ${t.intents.length} intents`;let e=ml(t),n=Z(e.status,e.label,`${t.partition.manifest.metadata.name} snapshot freshness`,e.detail,`partition-freshness:${t.partition.manifest.metadata.name}`);d=`${Z(t.health?.status,t.health?.displayStatus??`Selected`,`${t.partition.manifest.metadata.name} health`,t.health?.summary,`partition-health:${t.partition.manifest.metadata.name}`)} ${n} ${t.originLabel?`<span class="pill origin-pill origin-${b(t.origin??`native`)}" title="${b(t.originDetail??``)}">${y(t.originLabel)}</span>`:``} <span class="pill">${t.topology?.nodes?.length??0} nodes</span>`}if(e===`builderPanel`&&(u=t?`Compose intents and assets for ${t.partition.manifest.metadata.name}.`:`Compose a new partition or edit an existing one.`,d=t?`<span class="pill">${y(t.partition.manifest.metadata.name)}</span><span class="pill">${t.intents?.length??0} intents</span>`:``),e===`registryPanel`&&(u=`Agents, source repositories, and partition bindings.`),e===`trafficPanel`&&(u=`Native cloud, Kubernetes, and lb-edge load balancers.`),e===`runbooksPanel`&&(u=`Run versioned procedures, review history, and approve gated steps.`),e===`supplyChainPanel`&&(u=`Inspect image attestations, policy decisions, and CVE waivers.`),e===`setPanel`&&(u=`Named group of partitions; membership is virtual.`,d=``),(e===`unmanagedPanel`||e===`scanPanel`)&&(u=`Bring existing AWS stacks under repository ownership.`),e===`topologyPanel`&&(u=t?`Topology for ${t.partition.manifest.metadata.name}.`:`Select a partition to inspect its graph.`,d=t?`<span class="pill">${y(t.partition.manifest.metadata.name)}</span><span class="pill">${t.topology?.nodes?.length??0} nodes</span>`:``),e===`rolloutsPanel`&&(u=t?`Review archived rollout changes for ${t.partition.manifest.metadata.name}.`:`Select a partition to inspect rollout history.`,d=t?`<span class="pill">${y(t.partition.manifest.metadata.name)}</span><span class="pill">${K.rollouts?.rollouts?.length??0} rollouts</span>`:``),e===`flagsPanel`){let e=Array.isArray(K.flags?.flags)?K.flags.flags.length:0;u=t?`Inspect service-owned feature flags and kill switches for ${t.partition.manifest.metadata.name}.`:`Select a partition to inspect feature flags.`,d=t?`<span class="pill">${y(t.partition.manifest.metadata.name)}</span><span class="pill">${e} flags</span>${K.flags?.enabled?``:`<span class="pill">disabled</span>`}`:``}e===`historyPanel`&&(u=t?`Review deployments and state changes for ${t.partition.manifest.metadata.name}.`:`Select a partition to inspect history.`,d=t?`<span class="pill">${y(t.partition.manifest.metadata.name)}</span><span class="pill">${K.history?.deployments?.length??0} deployments</span>`:``),ve(`pageSubtitle`,u);let f=document.getElementById(`headerContextPills`);f&&(f.innerHTML=d,f.style.display=d.trim()?``:`none`);let p=document.getElementById(`topnavPartition`),m=e===`setPanel`?oo():s&&K.selectedPartition?K.selectedPartition:n.title||`Overview`;p&&(p.textContent=m)}function Z(e,t,n,r,i,a){let o=String(e??`neutral`).toLowerCase(),s=t??x(o),c=hl(i,o,r),l=(o===`failing`||o===`attention`||o===`drifted`||o===`drifted-locked`)&&c.length>0,u=a?` title="${b(a)}"`:``;return l?`<button type="button" class="badge badge-${b(o)} badge-clickable" data-diagnostic-title="${b((n??s).trim())}" data-diagnostic-detail="${b(c)}" aria-label="Show diagnostic details for ${b(s)}"${u}>${y(s)}</button>`:`<span class="badge badge-${b(o)}"${u}>${y(s)}</span>`}function ll(e){if(!e)return null;let t=String(e);if(t===`0001-01-01T00:00:00Z`||t===``)return null;let n=Date.parse(t);return Number.isFinite(n)?n:null}function ul(e){if(!e)return null;let t=Date.parse(String(e));return Number.isFinite(t)?t:null}function dl(e){let t=e?.state?.timestamps??{},n=[ll(t.lastCheckAt),ll(t.lastApplyAt),ll(t.lastDiffAt),ll(t.lastQueuedAt)].filter(e=>e!==null);return n.length===0?null:Math.max(...n)}function fl(e){let t=Math.max(0,Math.floor(e/1e3));if(t<60)return`${t}s ago`;let n=Math.floor(t/60);if(n<60)return`${n}m ago`;let r=Math.floor(n/60);return r<24?`${r}h ago`:`${Math.floor(r/24)}d ago`}function pl(e){let t=dl(e);if(t===null)return{status:`neutral`,label:`No sample`,detail:`No reconciliation timestamps are available yet for this intent.`};let n=Date.now()-t,r=n>ts;return{status:r?`attention`:`healthy`,label:r?`Stale ${fl(n)}`:`Fresh ${fl(n)}`,detail:`Last sampled ${fl(n)} at ${S(new Date(t).toISOString())}.`}}function ml(e){let t=(Array.isArray(e?.intents)?e.intents:[]).map(e=>dl(e)).filter(e=>e!==null);if(t.length===0)return{status:`neutral`,label:`No samples`,detail:`No intent reconciliation timestamps are available for this partition.`};let n=Math.max(...t),r=Date.now()-n,i=r>ts;return{status:i?`attention`:`healthy`,label:i?`Stale snapshot ${fl(r)}`:`Fresh snapshot ${fl(r)}`,detail:`Most recent intent sample is ${fl(r)} old (${S(new Date(n).toISOString())}).`}}function hl(e,t,n){let r=String(e??``).trim(),i=String(n??``).trim();return r?t===`failing`||t===`attention`||t===`drifted`||t===`drifted-locked`?i?(K.diagnosticDetails[r]=i,i):K.diagnosticDetails[r]??``:(delete K.diagnosticDetails[r],i):i}function gl(){let e=document.getElementById(`diagnosticsModal`);if(e)return e;let t=document.createElement(`div`);return t.id=`diagnosticsModal`,t.className=`diagnostics-modal hidden`,t.innerHTML=`
    <div class="diagnostics-modal-card" role="dialog" aria-modal="true" aria-labelledby="diagnosticsModalTitle">
      <div class="diagnostics-modal-header">
        <h3 id="diagnosticsModalTitle">Status details</h3>
        <button type="button" class="diagnostics-close" data-diagnostics-close="true" aria-label="Close diagnostics">×</button>
      </div>
      <pre id="diagnosticsModalBody" class="diagnostics-modal-body"></pre>
    </div>
  `,t.addEventListener(`click`,e=>{let n=e.target;(n===t||n.closest(`[data-diagnostics-close='true']`))&&vl()}),document.body.appendChild(t),t}function _l(e,t){let n=gl(),r=n.querySelector(`#diagnosticsModalTitle`),i=n.querySelector(`#diagnosticsModalBody`);r&&(r.textContent=e.trim()||`Status details`),i&&(i.textContent=t.trim()),n.classList.remove(`hidden`),document.body.classList.add(`diagnostics-open`)}function vl(){let e=document.getElementById(`diagnosticsModal`);e&&(e.classList.add(`hidden`),document.body.classList.remove(`diagnostics-open`))}function yl(e){let t=e.partition?.manifest?.spec?.reconciliation?.mode??`manual`,n=e.partition?.manifest?.spec?.labels?.managedBy??``,r=(e.intents??[]).some(e=>e.targetSummary&&e.targetSummary!==`Unassigned`),i=e.health?.pending??0,a=[];return a.push(`${i} asset${i===1?` is`:`s are`} in <strong>Planned</strong> state — no reconcile has run yet.`),n===`external-compose`&&a.push(`Resources in this partition are managed externally by Docker Compose.`),t===`manual`?r?a.push(`Click <strong>Reconcile now</strong> in the sidebar to run the first reconcile and deploy assets.`):a.push(`No pusher is assigned. Assets will stay in Planned state until a pusher is configured.`):a.push(`The reconciler will process these assets automatically in the next cycle.`),`<div class="info-callout mt-2"><span class="info-callout-icon">?</span><div><strong>Why is this partition Progressing?</strong><p>${a.join(` `)}</p></div></div>`}function bl(e){let t=[`component`,`role`,`stack`,`topology`],n=[];return t.forEach(t=>{e[t]&&n.push(e[t])}),[...new Set(n)]}function xl(e){return(K.detail?.intents??[]).find(t=>t.name===e)??null}function Sl(e,t){return xl(e)?.assets?.find(e=>e.name===t)??null}var Q={partition:`#F0E442`,intent:`#CC79A7`,runtime:`#0072B2`,config:`#009E73`,storage:`#56B4E9`,traffic:`#D55E00`,muted:`#8B949E`};function Cl(e){if(e.kind===`partition`)return Q.partition;if(e.kind===`intent`)return Q.intent;let t=Dl(e);return t===`runtime`?Q.runtime:t===`traffic`?Q.traffic:t===`storage`?Q.storage:t===`config`?Q.config:t===`infra`?Q.muted:Jl(e.assetType??e.kind)}function wl(e){if(e.kind===`partition`)return`◫`;if(e.kind===`intent`)return`⊞`;let t=Dl(e);return t===`runtime`?`▣`:t===`traffic`?`⇄`:t===`storage`?`⛁`:t===`config`?`≡`:t===`infra`?`⬡`:ql(e.assetType??e.kind)}function Tl(e){if(e.kind===`partition`)return`${e.meta?.reconciliation??`manual`} reconcile · ${e.meta?.deletionPolicy??`orphan`} delete`;if(e.kind===`intent`)return e.meta?.target??e.displayStatus??`Intent`;let t=String(e.meta?.provider??``),n=String(e.meta?.resourceType??e.meta?.cfnType??``);if(t===`gcp`)return El(n);if(t===`kubernetes`){let t=String(e.meta?.location??``);return t?`${n} · ${t}`:n}return`${Kl(e.assetType??e.kind)} · ${e.displayStatus??`Asset`}`}function El(e){let t=String(e??``),n=t.indexOf(`/`);return n<0?t:`${t.slice(0,n).replace(/\.googleapis\.com$/,``)} / ${t.slice(n+1)}`}function Dl(e){let t=String(e.meta?.provider??``),n=String(e.meta?.resourceType??e.meta?.cfnType??``);if(t===`gcp`)return n.startsWith(`run.googleapis.com/`)?`runtime`:n.startsWith(`storage.googleapis.com/`)||n.startsWith(`file.googleapis.com/`)?`storage`:n.startsWith(`secretmanager.googleapis.com/`)?`config`:n.startsWith(`sqladmin.googleapis.com/`)?`traffic`:n.startsWith(`logging.googleapis.com/`)||n.startsWith(`monitoring.googleapis.com/`)?`config`:n.startsWith(`compute.googleapis.com/`)||n.startsWith(`servicenetworking.googleapis.com/`)?`infra`:``;if(t===`kubernetes`)switch(n.toLowerCase()){case`deployment`:return`runtime`;case`ingress`:return`traffic`;case`serviceaccount`:return`config`;case`persistentvolumeclaim`:return`storage`;case`networkpolicy`:return`infra`;default:return``}return``}var Ol=[`Compute`,`Network`,`Config`,`Storage`,`Operations`],kl={Compute:Q.runtime,Volume:Q.storage,Config:Q.config,ObjectStore:Q.storage,Database:Q.traffic,SQLDatabase:Q.traffic,LoadBalancer:Q.traffic,Observability:Q.config},Al={Image:`Container image reference (registry/name:tag@digest)`,Scale:`Desired replica count`,Env:`Environment variables injected at runtime`,Config:`ConfigMap or file mounts`,Storage:`Persistent volume mounts`,Ports:`Exposed service ports`,Port:`Service listener port`,Health:`Health check probe is configured`,CPU:`CPU resource limit/request`,Memory:`Memory resource limit/request`,Engine:`Storage engine or database type`,Version:`Engine version`,Database:`Database name`,Mode:`Deployment or storage mode`,Endpoint:`Connection endpoint address`,Size:`Volume storage capacity`,Access:`Volume access mode (e.g. ReadWriteOnce)`,Format:`Config file format (yaml / json / env)`,Files:`Config file definitions`,Inline:`Config data is defined inline in the manifest`,Targets:`Number of load balancer backend targets`,Listeners:`Number of load balancer listeners`,Buckets:`Object storage bucket names`,Provider:`Observability provider`,Receivers:`Telemetry input protocols`,Exporters:`Telemetry export destinations`,Outputs:`Output keys exposed to dependent intents`},jl={Scale:`fact-scale`,Ports:`fact-port`,Port:`fact-port`,CPU:`fact-resource`,Memory:`fact-resource`,Env:`fact-env`,Storage:`fact-storage`,Size:`fact-storage`,Engine:`fact-engine`,Version:`fact-engine`,Outputs:`fact-outputs`};function Ml(e){return e===`Release`?`fact-release`:jl[e]?` ${jl[e]}`:``}function Nl(e){return Al[e]??e}function Pl(e){return(K.catalog?.assetTypes??[]).find(t=>t.type===e)??null}function Fl(e){return e.replace(/\[\d+\]/g,`[]`)}function Il(e,t){let n=Fl(t),r=n.replace(/\[\]/g,``).split(`.`)[0];return(e??[]).find(e=>e.path===n||e.path===r)??null}function Ll(e,t){let n=Pl(e?.type??``);return Il(e?.hints,t)??Il(n?.hints,t)??Il(n?.fields,t)??null}function Rl(e,t=``){if(e==null||e===``)return[];if(Array.isArray(e))return e.length?e.flatMap((e,n)=>Rl(e,`${t}[${n}]`)):t?[{path:t,value:`[]`}]:[];if(typeof e==`object`){let n=Object.entries(e);return n.length?n.flatMap(([e,n])=>Rl(n,t?`${t}.${e}`:e)):t?[{path:t,value:`{}`}]:[]}return t?[{path:t,value:String(e)}]:[]}function zl(e){return e.replace(/\.(\d+)(?=\.|$)/g,`[$1]`)}function Bl(e,t=``){return e==null||e===``?[]:Array.isArray(e)?e.flatMap((e,n)=>Bl(e,`${t}[${n}]`)):typeof e==`object`?Object.entries(e).flatMap(([e,n])=>Bl(n,t?`${t}.${e}`:e)):[`${zl(t)} = ${String(e)}`]}function Vl(e){let t=e?.properties??{},n=Array.isArray(t.steps)?t.steps:[];if(!n.length)return``;let r=[t.target?`Target: ${t.target}`:``,t.type?`Type: ${t.type}`:``,t.interval?`Every ${t.interval}`:``,t.timeout?`Timeout ${t.timeout}`:``,t.retries==null?``:`${t.retries} retries`,t.enabled===!1?`Disabled`:``].filter(Boolean).map(e=>`<span class="fact">${y(e)}</span>`).join(``),i=n.map((e,t)=>{let n=e?.name?String(e.name):`Step ${t+1}`,r=e?.url?String(e.url):e?.address?`${e.address}${e.port?`:${e.port}`:``}`:[e?.method,e?.path].filter(Boolean).join(` `),i=[];r&&i.push(`<div class="probe-journey__row"><span class="probe-journey__label">Request</span><code class="probe-journey__code">${y(r)}</code></div>`);let a=Array.isArray(e?.expectStatus)?e.expectStatus:e?.expectStatus==null?[]:[e.expectStatus];a.length&&i.push(`<div class="probe-journey__row"><span class="probe-journey__label">Expects</span>${a.map(e=>`<code class="probe-journey__code">${y(String(e))}</code>`).join(``)}</div>`),e?.expectBody&&i.push(`<div class="probe-journey__row"><span class="probe-journey__label">Response body</span><span class="probe-journey__value">${y(String(e.expectBody))}</span></div>`);let o=Bl(e?.expectJson);o.length&&i.push(`<div class="probe-journey__row"><span class="probe-journey__label">Expected JSON</span>${o.map(e=>`<code class="probe-journey__code">${y(e)}</code>`).join(``)}</div>`);let s=Bl(e?.capture);s.length&&i.push(`<div class="probe-journey__row"><span class="probe-journey__label">Capture</span>${s.map(e=>`<code class="probe-journey__code">${y(e)}</code>`).join(``)}</div>`),e?.body&&i.push(`<div class="probe-journey__row"><span class="probe-journey__label">Request body</span><code class="probe-journey__code">${y(be(String(e.body),240))}</code></div>`);let c=e?.headers&&typeof e.headers==`object`?Object.entries(e.headers):[];c.length&&i.push(`<div class="probe-journey__row"><span class="probe-journey__label">Headers</span>${c.map(([e,t])=>`<code class="probe-journey__code">${y(`${e}: ${String(t)}`)}</code>`).join(``)}</div>`);let l=[`type`,`service`,`grpcMethod`,`timeout`,`insecureSkipVerify`].filter(t=>e?.[t]!=null&&e[t]!==``).map(t=>`<code class="probe-journey__code">${y(`${t}: ${String(e[t])}`)}</code>`).join(``);return l&&i.push(`<div class="probe-journey__row"><span class="probe-journey__label">Options</span>${l}</div>`),`<li class="probe-journey__step"><div class="probe-journey__step-head"><span class="probe-journey__index">${t+1}</span><strong class="probe-journey__step-title">${y(n)}</strong></div>${i.join(``)}</li>`}).join(``),a=Ul(e,{limit:2**53-1,truncateAt:200});return`<div class="probe-journey">
    <div class="probe-journey__meta">${r}</div>
    <ol class="probe-journey__steps">${i}</ol>
    ${a?`<details class="probe-journey__raw"><summary>Raw manifest properties</summary><div class="fact-row">${a}</div></details>`:``}
  </div>`}function Hl(e,t={}){return String(e?.type??``).toLowerCase()===`probe`&&Array.isArray(e?.properties?.steps)&&e.properties.steps.length>0?Vl(e):`<div class="fact-row">${Ul(e,t)}</div>`}function Ul(e,t={}){let n=t.limit??16,r=t.truncateAt??48,i=Pl(e?.type??``),a=new Map;(i?.fields??[]).forEach((e,t)=>{a.set(e.path,t)});let o=Rl(e?.properties??{}).sort((e,t)=>{let n=Fl(e.path),r=Fl(t.path),i=n.replace(/\[\]/g,``).split(`.`)[0],o=r.replace(/\[\]/g,``).split(`.`)[0],s=a.get(n)??a.get(i)??2**53-1,c=a.get(r)??a.get(o)??2**53-1;return s===c?e.path.localeCompare(t.path):s-c});if(!o.length)return``;let s=o.slice(0,n),c=s.map(t=>{let n=Ll(e,t.path);return`<span class="fact" title="${b([t.path,n?.title,n?.description].filter(Boolean).join(` - `))}">${y(`${t.path}: ${be(t.value,r)}`)}</span>`}).join(``);if(o.length===s.length)return c;let l=o.length-s.length;return`${c}<span class="fact" title="${l} more properties available">+${l} more</span>`}function Wl(e,t=[],n={}){let r=Object.entries(e??{}),i=n.limit??r.length,a=n.truncateAt??2**53-1,o=r.slice(0,i).map(([e,n])=>{let r=Il(t,`outputs.${e}`);return`<span class="fact" title="${b([`outputs.${e}`,r?.title,r?.description].filter(Boolean).join(` - `))}">${y(`${e}: ${be(String(n),a)}`)}</span>`}).join(``);if(r.length<=i)return o;let s=r.length-i;return`${o}<span class="fact" title="${s} more outputs available">+${s} more</span>`}function Gl(e){return Pl(e)?.category??`Other`}function Kl(e){return Pl(e)?.title??x(e)}function ql(e){return Pl(e)?.icon??`⬡`}function Jl(e){return kl[e]??Q.muted}function Yl(e){let t={Compute:Q.runtime,Network:Q.traffic,Config:Q.config,Storage:Q.storage,Operations:Q.config,Other:Q.muted};return t[e]??t.Other}function Xl(e){let t=new Map;return e.forEach(e=>{let n=Gl(e.type);t.set(n,(t.get(n)??0)+1)}),[...t.keys()].sort((e,t)=>{let n=Ol.indexOf(e),r=Ol.indexOf(t);return n===-1&&r===-1?e.localeCompare(t):n===-1?1:r===-1?-1:n-r}).map(e=>({category:e,count:t.get(e)}))}function Zl(e){let t=new Map;return e.forEach(e=>{let n=Gl(e.type);t.has(n)||t.set(n,[]),t.get(n).push(e)}),[...t.keys()].sort((e,t)=>{let n=Ol.indexOf(e),r=Ol.indexOf(t);return n===-1&&r===-1?e.localeCompare(t):n===-1?1:r===-1?-1:n-r}).map(e=>({category:e,assets:t.get(e).sort((e,t)=>e.name.localeCompare(t.name))}))}function Ql(){document.querySelectorAll(`[data-tab-target]`).forEach(e=>{e.addEventListener(`click`,()=>J(e.dataset.tabTarget,e.dataset.openScope))}),tt($),Rt($),un($),vn($),Aa($),Ka($),document.getElementById(`adoptScanButton`)?.addEventListener(`click`,()=>J(`scanPanel`)),ao({getOverview:()=>K.overview,getSelectedPartition:()=>K.selectedPartition,getSelectedSet:()=>K.selectedSet,onSelectPartition:e=>{K.selectedSet=``,J(`overviewPanel`),Os(e).catch($)},onOpenSet:e=>{K.selectedSet=e,e?J(`setPanel`):(K.selectedPartition=``,J(`overviewPanel`))},onOpenConnections:()=>J(`registryPanel`),onChanged:()=>X(),onToast:C,onError:$}),document.querySelectorAll(`[data-adopt-tab]`).forEach(e=>{e.addEventListener(`click`,()=>J(e.dataset.adoptTab??`unmanagedPanel`))}),document.getElementById(`assignmentCard`)?.addEventListener(`click`,e=>{let t=e.target,n=t.closest(`[data-copy]`);if(n){let e=n.dataset.copy??``;navigator.clipboard?.writeText(e).then(()=>C(`Copied to clipboard`,`success`)).catch(()=>C(`Could not copy`,`error`));return}t.closest(`[data-assignment-action]`)?.dataset.assignmentAction===`connections`&&J(`registryPanel`)}),document.getElementById(`refreshButton`)?.addEventListener(`click`,()=>Ds(!0).catch($)),document.getElementById(`reconcileButton`)?.addEventListener(`click`,eu),document.getElementById(`overviewCreatePartitionButton`)?.addEventListener(`click`,()=>{J(`builderPanel`,`new`)}),document.getElementById(`appGridSearch`)?.addEventListener(`input`,Gs),document.getElementById(`historyFilter`)?.addEventListener(`input`,Y),document.getElementById(`historyGroupToggle`)?.addEventListener(`change`,Y),document.getElementById(`historyApply`)?.addEventListener(`click`,()=>Rs().catch($)),document.getElementById(`historyReset`)?.addEventListener(`click`,()=>zs().catch($)),document.getElementById(`refreshRolloutsButton`)?.addEventListener(`click`,()=>{Vs(!0).catch($),Ts()}),[`showContainEdges`,`showJoinEdges`,`showAssetEdges`,`showOutputEdges`,`showSemanticEdges`,`showUsesEdges`,`showInfrastructure`].forEach(e=>{document.getElementById(e)?.addEventListener(`change`,ol)}),document.getElementById(`topologyZoomOut`)?.addEventListener(`click`,()=>tu(-.1)),document.getElementById(`topologyZoomIn`)?.addEventListener(`click`,()=>tu(.1)),document.getElementById(`topologyResetLayout`)?.addEventListener(`click`,()=>{K.topology.nodePositions={},ol()}),document.addEventListener(`click`,e=>{let t=e.target.closest(`[data-diagnostic-detail]`);t&&(e.preventDefault(),_l(t.dataset.diagnosticTitle??`Status details`,t.dataset.diagnosticDetail??`No diagnostic details were provided.`))}),document.addEventListener(`keydown`,e=>{e.key===`Escape`&&vl()}),gl(),$l()}function $l(){let e=document.getElementById(`refreshSlider`),t=document.getElementById(`refreshIntervalLabel`),n=document.getElementById(`refreshPopover`),r=document.getElementById(`syncIndicator`);if(!e||!n||!r)return;let i=Math.round(K.refreshIntervalMs/1e3);e.value=String(Math.min(Yo/1e3,Math.max(Jo/1e3,i))),t&&(t.textContent=`${e.value}s`);function a(){n.classList.contains(`hidden`)?n.classList.remove(`hidden`):n.classList.add(`hidden`)}r.addEventListener(`click`,e=>{e.stopPropagation(),a()}),e.addEventListener(`input`,()=>{let n=Number(e.value);t&&(t.textContent=`${n}s`)}),e.addEventListener(`change`,()=>{let t=Number(e.value);if(!(!Number.isFinite(t)||t<1)){K.refreshIntervalMs=t*1e3;try{localStorage.setItem(qo,String(K.refreshIntervalMs))}catch{}xs()}}),document.addEventListener(`click`,e=>{if(n.classList.contains(`hidden`))return;let t=e.target;!n.contains(t)&&t!==r&&n.classList.add(`hidden`)})}async function eu(){let e=K.selectedPartition;if(!e){C(`Select a partition first.`,`error`);return}await v(`/api/partitions/${encodeURIComponent(e)}/reconcile`,{method:`POST`}),ws(),C(`Reconciliation requested.`,`success`),await Ds(!1),await Os(e,!1)}function tu(e){let t=document.getElementById(`topologyCanvas`),n=ru(K.topology.zoom,.4,2.5),r=ru(Math.round((n+e)*100)/100,.4,2.5);if(n===r)return;let i=t?t.scrollLeft+t.clientWidth/2:0,a=t?t.scrollTop+t.clientHeight/2:0;if(K.topology.zoom=r,ol(),t){let e=r/n;t.scrollLeft=Math.max(0,i*e-t.clientWidth/2),t.scrollTop=Math.max(0,a*e-t.clientHeight/2)}nu()}function nu(){let e=K.topology.zoom,t=document.getElementById(`topologyZoomOut`),n=document.getElementById(`topologyZoomIn`),r=document.getElementById(`topologyZoomValue`);r&&(r.textContent=`${Math.round(e*100)}%`),t&&(t.disabled=e<=.4),n&&(n.disabled=e>=2.5)}function ru(e,t,n){return Math.min(n,Math.max(t,e))}function $(e){C(e?.message??`Unexpected error`,`error`)}async function iu(){try{K.catalog=await v(`/api/catalog`)}catch{}}iu();