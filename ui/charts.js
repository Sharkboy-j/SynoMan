'use strict';

const $ = selector => document.querySelector(selector);
const colors = {cpu:'#146cce', memory:'#8153c4', cache:'#ca690e', disk:'#00856e', volume:'#3872bb', receive:'#057ba5', send:'#ca690e'};
const shapes = {
    cpu: 'M4 4h12v12H4zM7 7h6v6H7zM7 1v3m6-3v3M7 16v3m6-3v3M1 7h3m-3 6h3m12-6h3m-3 6h3',
    memory: 'M2 5h16v9H2zM5 8v3m3-3v3m4-3v3m3-3v3M5 14v2m3-2v2m4-2v2m3-2v2',
    network: 'M6 3v14m-4-4 4 4 4-4m4 4V3m-4 4 4-4 4 4',
    disk: 'M2 13l3-9h10l3 9M2 13h16v4H2zm12 2h1'
};
const charts = [];
const tip = $('#tip');
const numbers = [0,1,2].map(digits => new Intl.NumberFormat(locale, {maximumFractionDigits:digits}));
const decimal = (n, digits=1) => numbers[digits].format(n);
const pct = n => decimal(n) + (language === 'ru' ? ' %' : '%');
const usable = n => Number.isFinite(n) && n >= 0;
const rate = n => usable(n) ? bytes(n) + '/' + labels.second : '—';
const percentOf = (n,total) => total ? n * 100 / total : 0;
const clock = timestamp => {
    const date = new Date(timestamp);
    return date.toTimeString().slice(0,8) + (language === 'ru' ? ',' : '.') + String(date.getMilliseconds()).padStart(3,'0');
};

function bytes(n) {
    if (usable(n) === false) return '—';
    const units = byteBase === 1024 ? labels.binaryBytes : labels.decimalBytes;
    let scaled = n, unit = 0;
    while (scaled >= byteBase && unit < units.length-1) {
        scaled /= byteBase;
        unit++;
    }
    return decimal(scaled, scaled >= 100 || unit === 0 ? 0 : 1) + ' ' + units[unit];
}

function element(tag, parent, className='', text='') {
    const el = document.createElement(tag);
    if (className) el.className = className;
    if (text) el.textContent = text;
    parent.append(el);
    return el;
}

const reducedMotion = matchMedia('(prefers-reduced-motion: reduce)');

// Между замерами плавно сменяем две реальные подписи, сохраняя точные значения и единицы.
function showReading(target, text) {
    let layers = target.firstElementChild;
    if (layers == null) layers = element('span',target,'reading');
    const previous = layers.firstElementChild;
    if (previous?.textContent === text) return;
    const current = document.createElement('span');
    current.textContent = text;
    if (previous == null || paused || duration === 0 || reducedMotion.matches || document.hidden) {
        layers.replaceChildren(current);
        return;
    }
    previous.setAttribute('aria-hidden','true');
    layers.replaceChildren(current,previous);
    const transition = {duration:Math.min(190,intervalMS*0.38),easing:'ease-in-out'};
    current.animate({opacity:[0,1]},transition);
    previous.animate({opacity:[1,0]},{...transition,fill:'forwards'}).onfinish = () => previous.remove();
}

function series(name,color,read,help=name) {
    return {name,color,read,help};
}

function chart(parent, title, lines, format, options={}) {
    const box = element(options.click ? 'button' : 'div', parent, 'chart ' + (options.size || ''));
    box.style.setProperty('--ink',lines[0].color);
    if (options.click) {
        box.addEventListener('click',options.click);
        box.setAttribute('aria-label',labels.openCharts + ' · ' + title);
    }
    const header = element('div',box,'chart-top');
    const label = element('span',header,'chart-title');
    if (options.icon) {
        const svg = document.createElementNS('http://www.w3.org/2000/svg','svg');
        svg.setAttribute('viewBox','0 0 20 20');
        const path = document.createElementNS(svg.namespaceURI,'path');
        path.setAttribute('d',shapes[options.icon]);
        svg.append(path);
        label.append(svg);
    }
    label.append(title);
    const reading = element('span',header,'chart-number');
    if (options.stackTotal) reading.title = options.stackTotal.help;
    const plot = element('div',box,'plot');
    const grid = element('canvas',plot);
    const canvas = element('canvas',plot);
    const trace = document.createElement('canvas');
    const meta = element('div',box,'chart-meta');
    const keys = options.note ? [] : lines.map((line,i) => {
        const key = element('span',meta,'key');
        key.title = line.help;
        key.style.setProperty('--key',line.color);
        element('span',key,'key-label',line.name);
        element('span',key,'key-short',options.shortLabels?.[i] ?? (i === 0 ? '↓' : '↑'));
        return element('span',key,'key-number');
    });
    if (keys.length===2) meta.classList.add('paired');
    if (options.shortLabels) meta.classList.add('named');
    const extra = options.extra ? element('span',meta,'chart-extra') : null;
    if (extra && options.extraTitle) extra.title = options.extraTitle;
    // У верхней границы своя серия. В легенде и подсказке сохраняем исходные доли.
    const curves = options.stackTotal ? [lines[0],options.stackTotal] : lines;
    const details = options.stackTotal ? [...lines,options.stackTotal] : lines;
    const spec = {box, grid, trace, canvas, lines, curves, details, format, options, reading, keys, meta, extra, title};
    charts.push(spec);
    visibility.observe(canvas);
    canvas.chart = spec;
    canvas.addEventListener('pointermove',event => {
        const rect = canvas.getBoundingClientRect();
        spec.cursor = {x:event.clientX - rect.left, left:event.clientX, top:event.clientY};
        locate(spec);
        paint(spec,phase(performance.now()));
    });
    canvas.addEventListener('pointerleave',() => {
        spec.cursor = null;
        tip.hidden = true;
        spec.marker = null;
        paint(spec,phase(performance.now()));
    });
    return box;
}

function niceMax(peak) {
    if (peak <= 0) return 1;
    const power = 10 ** Math.floor(Math.log10(peak));
    return [1,1.25,1.5,2,2.5,3,4,5,6,8,10].find(step => step * power >= peak) * power;
}

const visibility = new IntersectionObserver(entries => {
    for (const entry of entries) {
        const spec = entry.target.chart;
        spec.visible = entry.isIntersecting;
        if (spec.visible && spec.last !== samples.at(-1)?.T) {
            prepare(spec);
            paint(spec,phase(performance.now()));
        }
    }
});

let frame, startedAt, duration = 0, lastCount = 0, frames = 0;
let windowStart = 0, scrollMS = 0;
const phase = now => duration ? Math.min(1,Math.max(0,(now-startedAt)/duration)) : 1;

function advanceClock(reset) {
    const latest = samples.at(-1);
    startedAt = performance.now();
    duration = reset || latest.gapBefore ? 0 : Math.min(latest.elapsed,intervalMS);
    // Пока история заполняет окно, его левая граница может за шаг пройти лишь часть интервала.
    const start = Math.min(latest.T-5000,Math.max(oldest,latest.T-period*1000));
    scrollMS = duration ? start-windowStart : 0;
    windowStart = start;
    const firstFrameStart = windowStart-scrollMS;
    // Оставляем опору для кривой за левым краем первого кадра, в том числе на границе часа.
    while (samples.length>1 && samples[1].T<=firstFrameStart) samples.shift();
}

function stopMotion() {
    cancelAnimationFrame(frame);
    frame = null;
    duration = 0;
    frames = 0;
    $('#fps').textContent = '';
    for (const spec of charts) paint(spec,1);
}

function animate(now) {
    const position = phase(now);
    for (const spec of charts) {
        if (spec.visible !== false) paint(spec,position);
    }
    frames++;
    if (now-lastCount >= 1000) {
        const seconds = (now-lastCount)/1000;
        $('#fps').textContent = seconds<1.5 ? Math.round(frames/seconds) + ' FPS' : '';
        lastCount = now;
        frames = 0;
    }
    if (paused || now-startedAt > Math.max(intervalMS,duration)+600 || charts.length===0) {
        stopMotion();
    } else {
        frame = requestAnimationFrame(animate);
    }
}

function refreshCharts() {
    for (const spec of charts) {
        if (spec.visible === false) continue;
        prepare(spec);
        if (spec.cursor) locate(spec);
    }
    if (paused || charts.length === 0) {stopMotion();return;}
    if (frame == null) {
        lastCount = performance.now();
        frame = requestAnimationFrame(animate);
    }
}

function surface(canvas,w,h,dpr) {
    const width = Math.round(w*dpr), height = Math.round(h*dpr);
    if (canvas.width !== width || canvas.height !== height) {
        canvas.width = width;
        canvas.height = height;
    }
    const ctx = canvas.getContext('2d');
    ctx.setTransform(dpr,0,0,dpr,0,0);
    ctx.clearRect(0,0,w,h);
    return ctx;
}

function grouping(span, width) {
    // У каждого интервала стабильные границы по часам NAS даже при прокрутке.
    const spacing = span / width;
    if (samples.length < width*0.35) return 0;
    return [1000,2000,5000,10000,15000,30000,60000,120000,300000].find(ms => ms >= spacing * 4) || 300000;
}

function aggregate(line, group) {
    const points = [];
    let first, last, windowStart, sum = 0, elapsed = 0, peak = 0;
    function append() {
        if (elapsed) points.push({T:last,first,n:sum/elapsed,peak});
        sum = elapsed = peak = 0;
    }
    for (const p of samples) {
        const n = line.read(p);
        if (usable(n) === false) {
            append();
            last = null;
            continue;
        }
        const start = Math.floor(p.T / group) * group;
        if (last == null || start !== windowStart || p.gapBefore) {
            append();
            windowStart = start;
            first = p.T;
            if (last == null || p.gapBefore) points.push(null);
        }
        // При смене частоты частые замеры не должны перетягивать на себя среднее.
        sum+=n*p.elapsed;
        elapsed+=p.elapsed;
        peak=Math.max(peak,n);
        last=p.T;
    }
    append();
    if (last == null) points.push(null);
    return points;
}

const averagePeriod = ms => labels.average + ' ' + decimal(ms/1000,0) + ' ' + labels.second;

function drawGrid(spec,axes,mini,start) {
    const {w,h,right,top,bottom,last,grid,dpr,scale,format} = spec;
    const ctx = surface(grid,w,h,dpr);
    ctx.beginPath();
    const columns = Math.max(3,Math.floor(w/(mini ? 27 : 46)));
    const rows = mini ? 2 : 4;
    for (let i=0;i<=columns;i++) {
        const x = Math.floor(right*i/columns) + 0.5;
        ctx.moveTo(x,top);ctx.lineTo(x,bottom);
    }
    for (let i=0;i<=rows;i++) {
        const y = Math.floor(top + i*(bottom-top)/rows) + 0.5;
        ctx.moveTo(0,y);ctx.lineTo(right,y);
    }
    ctx.lineWidth = 1;
    ctx.strokeStyle = '#e0e8f1';
    ctx.stroke();
    if (axes) {
        ctx.fillStyle = '#607790';
        ctx.font = '10.5px -apple-system, BlinkMacSystemFont, Segoe UI, sans-serif';
        ctx.textAlign = 'left';
        ctx.fillText(clock(start).slice(0,8),0,h-2);
        ctx.textAlign = 'center';
        const middle = spec.group ? averagePeriod(spec.group) : labels.upTo + ' ' + format(scale);
        ctx.fillText(middle,w/2,h-2,Math.max(w-100,48));
        ctx.textAlign = 'right';
        ctx.fillText(clock(last).slice(0,8),right,h-2);
    }
}

// В вершинах касательная горизонтальна. На склонах её наклон общий для соседних отрезков.
function tangent(incoming,outgoing) {
    if (incoming*outgoing<=0) return 0;
    return 2*incoming*outgoing/(incoming+outgoing);
}

const handleRatio = 0.4;
function curveTo(ctx,x0,y0,x1,y1,startSlope,endSlope=0,area=null) {
    if (x1<=x0) return;
    const handle = (x1-x0)*handleRatio;
    // У последнего интервала среднее меняется на ходу. Не выпускаем кривую за границы показаний.
    const low = Math.min(y0,y1), high = Math.max(y0,y1);
    const startY = Math.max(low,Math.min(high,y0+handle*startSlope));
    const endY = Math.max(low,Math.min(high,y1-handle*endSlope));
    ctx.bezierCurveTo(x0+handle,startY,x1-handle,endY,x1,y1);
    area?.bezierCurveTo(x0+handle,startY,x1-handle,endY,x1,y1);
}

function shadeBand(ctx,area,base,color) {
    // Из верхней области исключаем нижнюю, чтобы их цвета не смешивались.
    if (base) area.addPath(base);
    ctx.save();
    ctx.fillStyle = color;
    ctx.globalAlpha = 0.28;
    ctx.fill(area,'evenodd');
    ctx.restore();
    return area;
}

function prepare(spec) {
    if (samples.length === 0) return;
    const {canvas,lines,format,options,meta,reading,keys} = spec;
    const w=canvas.clientWidth, h=canvas.clientHeight;
    if (w === 0 || h === 0) return;
    const latest = samples.at(-1);
    const previous = samples.at(-2);
    const show = n => usable(n) ? format(n) : '—';
    showReading(reading,options.primary ? options.primary(latest) : show((options.stackTotal || lines[0]).read(latest)));
    if (options.note) showReading(meta,options.note(latest));
    if (spec.extra) showReading(spec.extra,options.extra(latest));
    if (options.connected) spec.box.classList.toggle('connected',options.connected());
    keys.forEach((key,i) => showReading(key,show(lines[i].read(latest))));

    const mini = options.size === 'compact' || options.size === 'adapter';
    const axes = mini === false && w>182 && h>60;
    const start = windowStart;
    const span = latest.T-start;
    const top=4, bottom=h-(axes ? 18 : 4), right=w-3;
    const xRate = right/span;
    const group = grouping(span,right);
    const groups = group ? spec.details.map(line => aggregate(line,group)) : null;
    let scale = options.max;
    if (scale == null || scale<=0) {
        let peak = 0;
        spec.details.forEach((line,index) => {
            for (const p of groups?.[index] || samples) {
                const n = groups ? p?.n : line.read(p);
                if (n > peak) peak=n;
            }
        });
        scale = niceMax(peak);
    }
    const dpr=window.devicePixelRatio || 1;
    const step = previous && latest.gapBefore === false ? latest.elapsed*xRate : 0;
    const oldScale = Math.min(scale*3,Math.max(scale/3,spec.scale || scale));
    const scroll = scrollMS*xRate;
    // При медленном обновлении за один шаг может сдвинуться целое окно графика.
    const padding = Math.ceil(scroll);
    const lastEnds = spec.last === previous?.T ? spec.ends : null;
    const ctx = surface(canvas,w,h,dpr);
    Object.assign(spec,{w,h,top,bottom,right,scale,oldScale,step,padding,mini,dpr,xRate,ctx,group,groups,scroll,last:latest.T});
    drawGrid(spec,axes,mini,start);

    // Историю рисуем один раз за замер. Между замерами сдвигаем готовый слой и достраиваем последний отрезок.
    const trace = surface(spec.trace,w+padding,h,Math.max(2,dpr));
    trace.translate(padding,0);
    trace.lineWidth = mini ? 1.4 : 1.7;
    trace.lineJoin = 'round';
    trace.lineCap = 'round';
    const yAt = n => bottom - Math.min(1,n/scale)*(bottom-top);
    let base;
    spec.ends = spec.curves.map((line,index) => {
        const grouped = groups?.[spec.details.indexOf(line)];
        const points = grouped || samples;
        const area = options.stackTotal ? new Path2D() : null;
        trace.beginPath();
        let prior = 0, before = null, anchor = 0, slope = 0;
        function closeBand() {
            if (area && prior) {
                area.lineTo(anchor,bottom);
                area.closePath();
            }
        }
        for (let i=0;i<points.length-1;i++) {
            const p=points[i];
            const n = grouped ? p?.n : line.read(p);
            if (usable(n) === false) {closeBand();prior=0;before=null;continue;}
            const x = (p.T-start)*xRate, y = yAt(n);
            if (prior===0 || p.gapBefore) {
                closeBand();
                slope=0;
                // Среднее первого интервала относится и к его началу, а не только к концу.
                const first = grouped ? (p.first-start)*xRate : x;
                trace.moveTo(first,y);
                trace.lineTo(x,y);
                if (area) {
                    area.moveTo(first,bottom);
                    area.lineTo(first,y);
                    area.lineTo(x,y);
                }
            } else {
                const next = points[i+1];
                const nextN = grouped ? next?.n : line.read(next);
                const connected = usable(nextN) && next.gapBefore !== true;
                const incoming = (y-yAt(before))/(x-anchor);
                const outgoing = connected ? (yAt(nextN)-y)/((next.T-p.T)*xRate) : 0;
                let nextSlope = tangent(incoming,outgoing);
                if (area && connected) {
                    // Ограничиваем сдвиг каждой контрольной точки половиной толщины полосы.
                    // Тогда обе кривые сохраняют порядок даже при почти нулевом I/O wait.
                    const wait = grouped ? groups[1][i]?.n : lines[1].read(p);
                    const handle = Math.max(x-anchor,(next.T-p.T)*xRate)*handleRatio;
                    const limit = usable(wait) ? (bottom-yAt(wait))/(2*handle) : 0;
                    nextSlope = Math.max(-limit,Math.min(limit,nextSlope));
                }
                curveTo(trace,anchor,yAt(before),x,y,slope,nextSlope,area);
                slope=nextSlope;
            }
            anchor=x;
            prior=p.T;
            before=n;
        }
        if (area) {
            closeBand();
            base = shadeBand(trace,area,base,line.color);
        }
        // Если почти вся память группы занята кэшем, пунктир оставляет видимой линию общего объёма.
        const dash = options.dashSecond && index === 1 ? [6,5] : null;
        if (dash) trace.setLineDash(dash);
        trace.strokeStyle=line.color;
        trace.stroke();
        if (dash) trace.setLineDash([]);
        const to = grouped ? grouped.at(-1)?.n : line.read(latest);
        if (area && grouped && before == null && usable(to)) {
            anchor = (grouped.at(-1).first-start)*xRate;
            before = to;
        }
        const from = step ? (lastEnds?.[index]?.to ?? before) : null;
        return {from,to,anchor,before,slope,color:line.color,dash};
    });
}

function horizontalTransform(spec,progress) {
    const remaining = 1-progress;
    const zoom = spec.right/(spec.right-remaining*(spec.step-spec.scroll));
    return {zoom,shift:remaining*spec.scroll*zoom};
}

function paint(spec,progress) {
    const {ctx,w,h,top,bottom,scale,oldScale,trace,right,ends,mini,marker} = spec;
    if (ctx == null) return;
    const {zoom,shift} = horizontalTransform(spec,progress);
    const factor = scale/(oldScale + (scale-oldScale)*progress);
    const yAt = n => bottom - Math.min(1,n/scale*factor)*(bottom-top);
    ctx.clearRect(0,0,w,h);
    ctx.save();
    ctx.beginPath();
    ctx.rect(0,0,w,bottom+3);
    ctx.clip();
    ctx.drawImage(trace,shift-spec.padding*zoom,bottom*(1-factor),(w+spec.padding)*zoom,h*factor);
    ctx.lineWidth=mini ? 1.4 : 1.7;
    ctx.lineCap='round';
    let base;
    for (const end of ends) {
        if (usable(end.to) === false) continue;
        let y=yAt(end.to);
        if (usable(end.from) && usable(end.before)) {
            y=yAt(end.from+(end.to-end.from)*progress);
            ctx.beginPath();
            const x0=end.anchor*zoom+shift, y0=yAt(end.before);
            ctx.moveTo(x0,y0);
            const area = spec.options.stackTotal ? new Path2D() : null;
            if (area) {
                area.moveTo(x0,bottom);
                area.lineTo(x0,y0);
            }
            curveTo(ctx,x0,y0,right,y,end.slope*factor/zoom,0,area);
            if (area) {
                area.lineTo(right,bottom);
                area.closePath();
                base = shadeBand(ctx,area,base,end.color);
            }
            if (end.dash) ctx.setLineDash(end.dash);
            ctx.strokeStyle=end.color;
            ctx.stroke();
            if (end.dash) ctx.setLineDash([]);
        }
        ctx.beginPath();
        ctx.fillStyle=end.color;
        ctx.arc(right,y,mini ? 2 : 2.5,0,Math.PI*2);
        ctx.fill();
    }
    if (marker) {
        const x = Math.min(right,(right+(marker.T-spec.last)*spec.xRate)*zoom+shift);
        ctx.beginPath();
        ctx.strokeStyle='#657f96';
        ctx.lineWidth=1;
        ctx.moveTo(x,top);ctx.lineTo(x,bottom);ctx.stroke();
        if (spec.groups == null) for (const line of spec.curves) {
            const n = line.read(marker);
            if (usable(n)) {
                ctx.beginPath();ctx.fillStyle=line.color;
                ctx.arc(x,yAt(n),3.2,0,Math.PI*2);ctx.fill();
            }
        }
    }
    ctx.restore();
}

function locate(spec) {
    if (spec.ctx == null || samples.length === 0) return;
    const {x,left,top:mouseY} = spec.cursor;
    const {zoom,shift} = horizontalTransform(spec,phase(performance.now()));
    const target = spec.last+((x-shift)/zoom-spec.right)/spec.xRate;
    let lo=0, hi=samples.length-1;
    while (lo<hi) {
        const mid=Math.floor((lo+hi)/2);
        if (samples[mid].T<target) lo=mid+1;
        else hi=mid;
    }
    if (lo>0 && target-samples[lo-1].T<samples[lo].T-target) lo--;
    const nearest=samples[lo];
    const stepMS = target>nearest.T ? samples[lo+1]?.IntervalMS ?? nearest.IntervalMS : nearest.IntervalMS;
    if (Math.abs(nearest.T-target)>Math.max(stepMS*1.2,3/spec.xRate)) {
        tip.hidden=true;
        spec.marker=null;
        return;
    }
    spec.marker=nearest;
    tip.replaceChildren();
    element('strong',tip,'',spec.title+' · '+clock(nearest.T));
    spec.details.forEach((line,index) => {
        const n=line.read(nearest);
        element('div',tip,'',line.name+'  '+(usable(n) ? spec.format(n) : '—'));
        const interval=spec.groups?.[index].find(p => p && p.first<=nearest.T && nearest.T<=p.T);
        if (interval) {
            element('div',tip,'interval',averagePeriod(spec.group)+' · '+spec.format(interval.n)+' · '+labels.peak+' '+spec.format(interval.peak));
        }
    });
    if (spec.options.stackTotal) {
        const total = spec.options.stackTotal.read(nearest);
        if (usable(total)) element('div',tip,'',labels.idle+'  '+spec.format(spec.scale-total));
    }
    tip.hidden=false;
    tip.style.left = Math.max(4,Math.min(innerWidth-tip.offsetWidth-5,left+14))+'px';
    tip.style.top = Math.max(4,mouseY+tip.offsetHeight+17 > innerHeight ? mouseY-tip.offsetHeight-12 : mouseY+14)+'px';
}
