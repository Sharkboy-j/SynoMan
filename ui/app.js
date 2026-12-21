'use strict';

const worker = new Worker('api.js' + new URL(document.currentScript.src).search);
const samples = [];
const ended = new Map();
const body = $('tbody');
const archive = $('#archive');
const search = $('#search');
const intervalPicker = $('#interval');
const byteBaseKey = 'SynoMan.byteBase';
const byteUnitButtons = document.querySelectorAll('#byteUnits button');
let byteBase = 1024;
let intervalMS = Number(intervalPicker.value), savingInterval = false;
let period = Number($('#period [aria-pressed=true]').dataset.seconds);
const headers = [...document.querySelectorAll('th')];
const rows = new Map();
const states = {
    R:labels.running,S:labels.sleeping,D:labels.waitingIO,I:labels.idle,
    Z:labels.zombie,T:labels.stopped,t:labels.tracing,X:labels.ended
};
const collator = new Intl.Collator(locale);
const identity = proc => proc.members ? 'group:' + proc.Group.Name : proc.PID + '-' + proc.Start;
const expandedGroups = new Set();
const collapsedSearchGroups = new Set();
const groupTitle = group => group.Container ? 'Docker · ' + group.Container : group.Name;
const processProtocols = () => system.ProcessUDP ? 'TCP + UDP' : labels.tcpOnly;
let version = 0, view = 'overview', resource = 'cpu';
let selected = null, paused = false, topology = '', sortKey = 'CPU', descending = true;
let system, processes = [], oldest, frozenOrder;
let devices = [], selectedDisk = null, bits = false;
const networkRX = series(labels.receive,colors.receive,p => p.Rx);
const networkTX = series(labels.send,colors.send,p => p.Tx);
const hasCPUTime = p => usable(p.CPU) && usable(p.IOWait);
const cpuLines = [
    series(labels.activeCPU,colors.cpu,p => hasCPUTime(p) ? p.CPU : undefined),
    series(labels.ioWait,colors.send,p => hasCPUTime(p) ? p.IOWait : undefined,labels.ioWaitHelp)
];
const cpuTotal = series(labels.total,colors.send,p =>
    hasCPUTime(p) ? Math.min(100,p.CPU+p.IOWait) : undefined,labels.totalCPUHelp);
const occupiedMemory = p => p.MemoryOccupied ?? p.Memory;
const memoryPercent = p => pct(percentOf(occupiedMemory(p),system.MemoryTotal));
const memoryLines = [
    series(labels.occupied,colors.memory,occupiedMemory),
    series(labels.cache,colors.cache,p => p.MemoryCached)
];
const totalRate = p => rate(p.Rx + p.Tx);
const cpuNote = p => labels.idle + ' ' + (hasCPUTime(p) ? pct(100-cpuTotal.read(p)) : '—') +
    '  ·  ' + labels.logicalCPUs + ' · ' + system.Cores.length;
const busyLine = (id,color) => series(labels.activity,color,p => p.Storage[id]?.[0]);
const diskNote = id => p => labels.shortRead + ' ' + rate(p.Storage[id]?.[1]) + ' · ' + labels.shortWrite + ' ' + rate(p.Storage[id]?.[2]);

function resources() {
    return [
        {id:'cpu',title:labels.processor,icon:'cpu',lines:cpuLines,format:pct,max:100,
            stackTotal:cpuTotal,shortLabels:[labels.shortActive,labels.ioWait]},
        {id:'ram',title:labels.memory,icon:'memory',lines:memoryLines,format:bytes,max:system.MemoryTotal,
            primary:memoryPercent,shortLabels:[labels.shortOccupied,labels.cache]},
        {id:'hdd',title:'HDD',icon:'disk',lines:[busyLine('hdd',colors.disk)],format:pct,max:100,note:diskNote('hdd')},
        {id:'net',title:labels.network,icon:'network',lines:[networkRX,networkTX],format:rate,primary:totalRate}
    ];
}

function openResource(id,diskName=null) {
    if (id === 'net') {setView('network');return;}
    resource = id;
    selectedDisk = diskName;
    setView('resources');
    const active = $('aside [aria-pressed=true]');
    if (active) active.scrollIntoView({block:'nearest',inline:'nearest'});
}

function overview() {
    for (const item of resources()) {
        chart($('#overview .summary'),item.title,item.lines,item.format,{
            ...item,click:() => openResource(item.id)
        });
    }
}

function detail() {
    const entries = resources();
    const current = entries.find(item => item.id === resource);
    const disk = devices.find(d => d.Name === selectedDisk);
    for (const item of entries) {
        const btn = chart($('aside'),item.title,item.lines,item.format,{
            ...item, icon:null, size:'compact',click:() => openResource(item.id)
        });
        btn.setAttribute('aria-pressed',String(item.id === resource));
    }
    const panel = $('#detailCharts');
    const add = (title,lines,format,options={}) => chart(panel,title,lines,format,options);
    $('#details h1').textContent = disk?.title || current.title;
    $('#allDisks').hidden = disk == null;
    const model = $('#model');
    if (resource === 'cpu') {
        model.textContent = system.Processor;
        add(labels.overallCPU,cpuLines,pct,{size:'full',max:100,stackTotal:cpuTotal,
            shortLabels:current.shortLabels,extra:cpuNote,extraTitle:labels.totalCPUHelp});
        system.Cores.forEach((_,i) => {
            add(labels.cpu + ' ' + i,[series(labels.utilization,colors.cpu,p => p.Cores[i])],pct,{
                max:100,note:() => labels.logicalCPU + ' ' + i
            });
        });
    } else if (resource === 'ram') {
        model.textContent = labels.total + ' ' + bytes(system.MemoryTotal);
        add(labels.physicalMemory,memoryLines,bytes,{
            size:'full',max:system.MemoryTotal,shortLabels:current.shortLabels,
            primary:p => bytes(occupiedMemory(p)) + ' · ' + memoryPercent(p),
            extra:p => labels.free + ' ' + bytes(system.MemoryTotal-occupiedMemory(p)) + '  ·  ' +
                labels.available + ' ' + bytes(system.MemoryTotal-p.Memory),
            extraTitle:labels.availableHelp
        });
        add(labels.swap,[series(labels.used,colors.cpu,p => p.Swap)],bytes,{
            size:'full',max:system.SwapTotal,note:p => bytes(p.Swap)+' '+labels.of+' '+bytes(system.SwapTotal)
        });
    } else {
        const id = disk?.Name || 'hdd';
        const disks = system.Disks.filter(d => d.HDD).length;
        model.textContent = disk ? [disk.Name,disk.Device === disk.Name ? '' : disk.Device,disk.Model,bytes(disk.Total)].filter(Boolean).join(' · ') : labels.physicalDisks+' · '+disks;
        const summary = element('div',panel,'storage-summary');
        chart(summary,labels.activity,[busyLine(id,disk?.color || colors.disk)],pct,{max:100,note:() => {
            if (disk == null) return labels.averageActivity;
            const live = devices.find(d => d.Name === id);
            return live.volume ? labels.used + ' ' + bytes(live.Used) + '  ·  ' + labels.free + ' ' + bytes(live.Total-live.Used) : labels.activeTime;
        }});
        chart(summary,labels.throughput,[
            series(labels.read,colors.disk,p => p.Storage[id]?.[1]),
            series(labels.write,colors.send,p => p.Storage[id]?.[2])
        ],rate,{primary:p => {
            const pair=p.Storage[id];
            return pair ? rate(pair[1]+pair[2]) : '—';
        }});
        chart(summary,'IOPS',[series('IOPS',colors.cpu,p => p.Storage[id]?.[3])],n => decimal(n,0),{note:() => labels.iops});
        if (devices.length === 0) return;
        const storage = element('section',panel,'storage');
        element('h2',storage,'',labels.storage);
        const grid = element('div',storage,'storage-grid');
        for (const device of devices) {
            const title = device.title === device.Name ? device.Name : device.title + ' · ' + device.Name;
            const btn = chart(grid,title,[busyLine(device.Name,device.color)],pct,{
                max:100,size:'compact',note:diskNote(device.Name),click:() => openResource('hdd',device.Name)
            });
            btn.setAttribute('aria-pressed',String(selectedDisk === device.Name));
        }
    }
}

function bitRate(bitsPerSecond) {
    const i = Math.min(3,Math.floor(Math.log10(Math.max(1,bitsPerSecond))/3));
    return decimal(bitsPerSecond / 1000**i) + ' ' + labels.bitRates[i];
}

function networkRate(bytesPerSecond) {
    return bits ? bitRate(bytesPerSecond * 8) : rate(bytesPerSecond);
}

function networkView() {
    const ports = system.Network.filter(port => port.Physical);
    const virtual = system.Network.length - ports.length;
    $('#virtualTitle').hidden = virtual === 0;
    $('#virtual').hidden = virtual === 0;
    chart($('#traffic'),labels.totalTraffic,[networkRX,networkTX],networkRate,{
        icon:'network',primary:p => networkRate(p.Rx+p.Tx)
    });
    element('span',$('#traffic .chart-meta'),'network-note',labels.portsTotal);
    system.Network.forEach((port,i) => {
        const lines = [
            series(labels.receive,colors.receive,p => p.Net[port.Name]?.[0]),
            series(labels.send,colors.send,p => p.Net[port.Name]?.[1])
        ];
        chart($(port.Physical ? '#ports' : '#virtual'),port.Name,lines,networkRate,{
            size:'adapter',primary:() => {
                const link = system.Network[i];
                if (link.Up === false) return link.Physical ? labels.disconnected : labels.disabled;
                if (link.Speed > 0) return bitRate(link.Speed * 1_000_000);
                return labels.enabled;
            }, connected:() => system.Network[i].Up
        });
    });
}

function processCharts() {
    const parent = $('#selected .summary');
    chart(parent,labels.processor,[series(labels.cpu,colors.cpu,p => p.Process?.[0])],pct,
        {icon:'cpu',max:100,note:() => labels.cpuShare});
    chart(parent,labels.memory,[series('RSS',colors.memory,p => p.Process?.[1])],bytes,
        {icon:'memory',note:() => labels.residentMemory});
    if (selected.Group || samples.some(p => usable(p.Process?.[7]))) {
        chart(parent,labels.groupTotal,[
            series(labels.occupied,colors.memory,p => p.Process?.[7]),
            series(labels.cache,colors.cache,p => p.Process?.[6])
        ],bytes,{icon:'memory',shortLabels:[labels.shortOccupied,labels.cache],dashSecond:true});
    }
    chart(parent,labels.disk,[
        series(labels.read,colors.disk,p => p.Process?.[2]),
        series(labels.write,colors.send,p => p.Process?.[3])
    ],rate,{icon:'disk',primary:p => p.Process && p.Process[2]>=0 ? rate(p.Process[2]+p.Process[3]) : '—'});
    chart(parent,labels.network,[
        series(labels.receive,colors.receive,p => p.Process?.[4]),
        series(labels.send,colors.send,p => p.Process?.[5])
    ],rate,{icon:'network',primary:p => {
        const rx = p.Process?.[4], tx = p.Process?.[5];
        return usable(rx) && usable(tx) ? rate(rx+tx) : '—';
    }});
}

function rebuild() {
    visibility.disconnect();
    charts.length = 0;
    tip.hidden = true;
    document.querySelectorAll('.charts,aside').forEach(section => section.replaceChildren());
    document.querySelectorAll('nav button').forEach(btn => btn.setAttribute('aria-pressed',String(view === btn.dataset.view)));
    $('#overview').hidden = view !== 'overview';
    $('#resources').hidden = view !== 'resources';
    $('#network').hidden = view !== 'network';
    $('#tasks').hidden = view === 'resources' || view === 'network';
    $('#selected').hidden = view !== 'tasks' || selected == null;
    if (system == null) return;
    if (view === 'overview') overview();
    else if (view === 'resources') detail();
    else if (view === 'network') networkView();
    else if (selected) processCharts();
}

function setView(next) {
    const changedQuery = selected != null && next !== 'tasks';
    if (changedQuery) selected = null;
    const scroll = $('aside').scrollTop;
    const left = $('aside').scrollLeft;
    view = next;
    $('main').scrollTop = 0;
    $('#details').scrollTop = 0;
    rebuild();
    $('aside').scrollTop = scroll;
    $('aside').scrollLeft = left;
    if (changedQuery) subscribe();
    render();
}

function selectProcess(p) {
    selected = p;
    if (p?.Group) expandedGroups.add(p.Group.Name);
    for (const sample of samples) delete sample.Process;
    setView('tasks');
    subscribe();
}

function changeSort(header) {
    const key = header.dataset.key;
    descending = key === sortKey ? descending === false : ['Name','User','State','PID'].includes(key) === false;
    sortKey = key;
    $('#list').scrollTop=0;
    renderTable();
}

for (const header of headers) {
    const title = header.textContent;
    header.replaceChildren();
    const btn = element('button',header,'',title);
    btn.addEventListener('click',() => changeSort(header));
}

function activateRow(p) {
    if (p.members == null) {
        selectProcess(p);
        return;
    }
    const toggles = search.value.trim() ? collapsedSearchGroups : expandedGroups;
    if (toggles.has(p.Group.Name)) toggles.delete(p.Group.Name);
    else toggles.add(p.Group.Name);
    renderTable();
}

function makeRow(group) {
    const tr = document.createElement('tr');
    tr.tabIndex=0;
    for (const header of headers) {
        const cell = tr.insertCell();
        if (header.dataset.key === 'CPU' || header.dataset.key === 'Memory') {
            cell.className = 'load';
            cell.style.setProperty('--bar',header.dataset.key === 'CPU' ? '#9ecfff8a' : '#cbb4f678');
        }
    }
    if (group) {
        tr.className = 'process-group';
        tr.cells[0].colSpan = 3;
        tr.cells[1].hidden = tr.cells[2].hidden = true;
        const label = element('div',tr.cells[0],'group-label');
        element('span',label,'group-name');
        element('span',label,'group-count');
    }
    tr.addEventListener('click',() => activateRow(tr.process));
    tr.addEventListener('keydown',event => {
        if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault();
            activateRow(tr.process);
        }
    });
    return tr;
}

function updateRow(tr,p) {
    tr.process = p;
    const closed = p.Last != null;
    const memory = closed ? null : p.Group;
    const fields = [p.Name,p.PID,p.User,closed ? '—' : pct(p.CPU),p.members ? '' : bytes(closed ? null : p.Memory),
        p.child ? '' : bytes(memory?.Cache),p.child ? '' : bytes(memory?.Total),
        p.IOAvailable && closed === false ? rate(p.Read) : '—',p.IOAvailable && closed === false ? rate(p.Write) : '—',
        closed ? '—' : rate(p.Rx),closed ? '—' : rate(p.Tx),
        closed ? '—' : p.Threads,closed ? clock(p.Last).slice(0,8) : states[p.State] || p.State];
    fields.forEach((text,i) => {
        if (p.members && i<3) return;
        const cell = tr.cells[i];
        if (i>=3 && i<fields.length-1) showReading(cell,String(text));
        else if (cell.textContent !== String(text)) cell.textContent = text;
    });
    tr.cells[3].style.setProperty('--share', (closed ? 0 : p.CPU) + '%');
    tr.cells[4].style.setProperty('--share', (closed || p.members ? 0 : Math.min(100,percentOf(p.Memory,system.MemoryTotal)))+'%');
    if (closed === false) {
        tr.cells[5].title = p.Group ? groupTitle(p.Group) + ' · ' + labels.groupCacheHelp : labels.groupUnavailable;
        tr.cells[6].title = p.Group ? groupTitle(p.Group) + ' · ' + labels.groupTotalHelp : labels.groupUnavailable;
    }
    if (p.members) {
        tr.setAttribute('aria-expanded',String(p.expanded));
        tr.querySelector('.group-name').textContent = p.Name;
        tr.querySelector('.group-count').textContent = p.members.length + ' PID';
        tr.title = groupTitle(p.Group) + ' · ' + (p.expanded ? labels.collapseGroup : labels.expandGroup);
        return;
    }
    tr.classList.toggle('group-child',p.child === true);
    tr.setAttribute('aria-selected',String(selected != null && identity(selected) === identity(p)));
    tr.title = p.Name + ' · PID ' + p.PID + ' · ' + p.User + (closed ? ' · ' + labels.lastActive + ' ' + clock(p.Last) : ' · ' + labels.openCharts);
}

function groupSummary(members) {
    const first = members[0], group = first.Group;
    const summary = {
        members,Group:group,Name:group.Container || group.Name.split('/').at(-1),
        State:group.Container ? 'Docker' : labels.group,User:first.User,PID:first.PID,Last:first.Last,
        CPU:0,Memory:0,Threads:0,Read:0,Write:0,Rx:0,Tx:0,IOAvailable:true
    };
    for (const p of members) {
        summary.CPU += p.CPU;
        summary.Threads += p.Threads;
        summary.Read += p.Read;
        summary.Write += p.Write;
        summary.IOAvailable &&= p.IOAvailable;
        summary.Rx = usable(p.Rx) && summary.Rx>=0 ? summary.Rx+p.Rx : -1;
        summary.Tx = usable(p.Tx) && summary.Tx>=0 ? summary.Tx+p.Tx : -1;
        if (p.Last != null) summary.Last = Math.max(summary.Last,p.Last);
        // RSS может включать одни и те же страницы. Максимум нужен только для сортировки.
        summary.Memory = Math.max(summary.Memory,p.Memory);
        summary.PID = Math.min(summary.PID,p.PID);
    }
    summary.CPU = Math.min(100,summary.CPU);
    return summary;
}

function processRows(list,query,compare) {
    const groups = new Map(), top = [];
    const matches = p => query === '' || (p.Name+' '+p.PID+' '+p.User).toLowerCase().includes(query);
    for (const p of list) {
        if (p.Group == null) {
            if (matches(p)) top.push(p);
            continue;
        }
        const name = p.Group.Name;
        if (groups.has(name) === false) groups.set(name,[]);
        groups.get(name).push(p);
    }
    let count = top.length;
    for (const [name,members] of groups) {
        const group = members[0].Group;
        const label = group.Container || name.split('/').at(-1);
        const visible = query === '' || label.toLowerCase().includes(query) ? members : members.filter(matches);
        if (visible.length === 0) continue;
        count += visible.length;
        if (members.length === 1 && group.Container == null) {
            top.push(members[0]);
            continue;
        }
        const summary = groupSummary(members);
        summary.expanded = query ? collapsedSearchGroups.has(name) === false : expandedGroups.has(name);
        if (summary.expanded) summary.children = visible.sort(compare);
        top.push(summary);
    }
    showReading($('#count'),query ? count + ' ' + labels.of + ' ' + list.length : String(count));
    const flat = [];
    for (const p of top.sort(compare)) {
        flat.push(p);
        if (p.expanded) for (const child of p.children) flat.push({...child,child:true});
    }
    return flat;
}

function renderTable() {
    if (system == null || $('#tasks').hidden) return;
    const historical = archive.checked;
    const list = historical ? [...ended.values()] : processes;
    const query = search.value.trim().toLowerCase();
    const column = historical && ['Name','PID','User'].includes(sortKey) === false ? 'Last' : sortKey;
    headers.at(-1).querySelector('button').textContent = historical ? labels.ended : labels.state;
    headers.at(-1).dataset.key = historical ? 'Last' : 'State';
    for (const header of headers) {
        const key = header.dataset.key;
        if (key === 'Rx' || key === 'Tx') {
            const direction = key === 'Rx' ? labels.receiveHelp : labels.sendHelp;
            header.title = direction + ' · ' + processProtocols() + '. ' + labels.networkLimits;
        }
        header.querySelector('button').disabled = historical && ['Name','PID','User','Last'].includes(key) === false;
        if (key === column) header.setAttribute('aria-sort',descending ? 'descending' : 'ascending');
        else header.removeAttribute('aria-sort');
    }
    const groupKey = column === 'GroupCache' ? 'Cache' : column === 'GroupTotal' ? 'Total' : null;
    const sortValue = p => {
        if ((column === 'Read' || column === 'Write') && p.IOAvailable === false) return undefined;
        return groupKey ? p.Group?.[groupKey] : p[column];
    };
    matchingRows = processRows(list,query,(a,b) => {
        if (frozenOrder) return (frozenOrder.get(identity(a)) ?? Infinity) - (frozenOrder.get(identity(b)) ?? Infinity);
        const left = sortValue(a), right = sortValue(b);
        if (usable(left) !== usable(right)) return usable(left) ? -1 : 1;
        if (groupKey && left === right && a.Memory !== b.Memory) return b.Memory - a.Memory;
        const cmp = typeof left === 'string' ? collator.compare(left,right) : left - right;
        return (descending ? -cmp : cmp) || a.PID-b.PID;
    });
    $('#empty').hidden = matchingRows.length > 0;
    renderVisibleRows();
}

let matchingRows = [];
const topGap = element('tr',body,'spacer');
const bottomGap = element('tr',body,'spacer');
for (const gap of [topGap,bottomGap]) {
    gap.setAttribute('aria-hidden','true');
    gap.insertCell().colSpan = headers.length;
}

function renderVisibleRows() {
    if ($('#tasks').hidden) return;
    const list = $('#list');
    const height = 33;
    const from = Math.max(0, Math.min(matchingRows.length - 1,Math.floor(list.scrollTop / height)) - 8);
    const until = Math.min(matchingRows.length,from+Math.ceil(list.clientHeight/height)+16);
    const matches = matchingRows.slice(from,until);
    topGap.cells[0].style.height = from*height + 'px';
    bottomGap.cells[0].style.height = (matchingRows.length-until)*height + 'px';
    const present = new Set(matches.map(identity));
    for (const [id,row] of rows) {
        if (present.has(id) === false) {
            row.remove();
            rows.delete(id);
        }
    }
    let cursor = topGap.nextElementSibling;
    for (const p of matches) {
        const id = identity(p);
        let row = rows.get(id);
        if (row == null) {
            row=makeRow(p.members != null);
            rows.set(id,row);
        }
        updateRow(row,p);
        if (cursor === row) cursor=cursor.nextElementSibling;
        else body.insertBefore(row,cursor);
    }

}

function render() {
    if (system == null || samples.length === 0) return;
    const last = samples.at(-1).T;
    $('#host').textContent = [system.Host,system.Model,labels.cpu+' × '+system.Cores.length,bytes(system.MemoryTotal)].filter(Boolean).join('   ·   ');
    const length = Math.min(3600,Math.max(1,Math.round((last-oldest)/1000)));
    const minutes = length>=60 ? Math.floor(length/60)+' '+labels.minute+' ' : '';
    $('#history').textContent = labels.history+' '+(length===3600 ? labels.hour1 : minutes + length%60 + ' ' + labels.second);
    $('time').textContent = clock(last);
    if (selected) {
        const p = processes.find(p => identity(p) === identity(selected));
        if (p?.Group) {
            const firstGroup = selected.Group == null;
            selected = p;
            if (firstGroup) rebuild();
        }
        $('#selected h2').textContent = (p || selected).Name;
        const info = $('#identity');
        const group = (p || selected).Group;
        const details = ['PID ' + selected.PID,selected.User,p ? (states[p.State] || p.State) : labels.ended,processProtocols()];
        if (group) {
            details.push(group.Container ? groupTitle(group) : labels.group + ' ' + group.Name.split('/').at(-1));
            if (p) details.push(labels.groupProcesses + ' ' + processes.filter(row => row.Group?.Name === group.Name).length);
        }
        info.textContent = details.join(' · ');
        info.title = group ? groupTitle(group) + ' · ' + labels.groupTotalHelp : labels.groupUnavailable;
    }
    renderTable();
    refreshCharts();
}

function updateStatus() {
    $('#status').textContent = paused ? labels.paused : '';
    $('#status').classList.toggle('live',paused === false);
    const action = paused ? labels.resumeView : labels.pauseView;
    $('#pause').title=action;
    $('#pause').setAttribute('aria-label',action);
    $('#pause path').setAttribute('d',paused ? 'M6 4l9 6-9 6z' : 'M7 4v12M13 4v12');
}

function displayInterval(ms) {
    intervalMS = ms;
    if (savingInterval === false) {
        if (Number(intervalPicker.value) !== ms) intervalPicker.value = String(ms);
        intervalPicker.disabled = false;
    }
}

intervalPicker.disabled = true;
intervalPicker.addEventListener('change',() => {
    savingInterval = true;
    intervalPicker.disabled = true;
    $('#intervalError').hidden = true;
    worker.postMessage({SetIntervalMS:Number(intervalPicker.value)});
});

function subscribe() {
    paused = false;
    updateStatus();
    const query = {Seconds:period, Archive:archive.checked, version:++version};
    if (selected) query.Selected = {PID:selected.PID,Start:selected.Start};
    worker.postMessage(query);
}

worker.onmessage = ({data}) => {
    if ('intervalMS' in data) {
        savingInterval = false;
        displayInterval(data.intervalMS ?? intervalMS);
        $('#intervalError').hidden = data.intervalMS != null;
        return;
    }
    if (data.version !== version) return;
    const notice = $('#notice');
    if (data.error) {
        stopMotion();
        notice.hidden=false;
        notice.textContent = data.error === 'auth' ? labels.authError : labels.serviceError;
        $('#status').textContent=labels.offline;
        $('#status').classList.remove('live');
        return;
    }
    const snapshot = data.snapshot;
    if (snapshot.IntervalMS != null) displayInterval(snapshot.IntervalMS);
    notice.hidden=true;
    $('main').hidden=false;
    $('footer').hidden=false;
    updateStatus();
    system = snapshot.System;
    system.Disks ??= [];
    system.Volumes ??= [];
    system.Network ??= [];
    system.Cores ??= [];
    processes = snapshot.Processes || [];
    oldest = snapshot.Oldest;
    if (snapshot.Reset) {
        samples.length=0;
        ended.clear();
    }
    for (const p of snapshot.Points) {
        const previous = samples.at(-1);
        const elapsed = p.T-previous?.T;
        p.gapBefore = previous == null || elapsed<=0 || elapsed>p.IntervalMS*1.7;
        p.elapsed = p.gapBefore ? p.IntervalMS : elapsed;
        samples.push(p);
    }
    advanceClock(snapshot.Reset || snapshot.Points.length>1);
    const cutoff = Math.max(oldest,samples.at(-1).T-period*1000);
    for (const p of snapshot.Closed || []) ended.set(identity(p),p);
    for (const [key,p] of ended) if (p.Last<cutoff) ended.delete(key);
    if (ended.size) for (const p of processes) ended.delete(identity(p));
    devices = [
        ...system.Disks.map(d => ({...d,title:d.Name.replace(/^sata(\d+)$/,labels.disk+' $1'),color:colors.disk})),
        ...system.Volumes.map(d => ({...d,title:d.Name.replace(/^\/volume(\d+)$/,labels.volume+' $1'),color:colors.volume,volume:true}))
    ];
    const shape = JSON.stringify([system.Cores.length,devices.map(d=>d.Name),system.Network.map(port=>[port.Name,port.Physical])]);
    if (shape !== topology) {
        if (devices.some(d => d.Name === selectedDisk) === false) selectedDisk = null;
        topology=shape;
        rebuild();
    }
    render();
};

function updateByteButtons() {
    for (const btn of byteUnitButtons) {
        btn.setAttribute('aria-pressed',String(Number(btn.dataset.base) === byteBase));
    }
}

try {
    if (localStorage.getItem(byteBaseKey) === '1000') byteBase = 1000;
} catch {
    // В браузере с заблокированным хранилищем выбор действует до закрытия окна.
}
updateByteButtons();
byteUnitButtons.forEach(btn => btn.addEventListener('click',() => {
    const base = Number(btn.dataset.base);
    if (base === byteBase) return;
    byteBase = base;
    updateByteButtons();
    try {
        localStorage.setItem(byteBaseKey,String(byteBase));
    } catch {}
    rebuild();
    render();
}));

document.querySelectorAll('#units button').forEach(btn => btn.addEventListener('click',() => {
    bits = btn.dataset.bits === 'true';
    document.querySelectorAll('#units button').forEach(b => b.setAttribute('aria-pressed',String(b===btn)));
    rebuild();
    render();
}));
document.querySelectorAll('nav button').forEach(btn => btn.addEventListener('click',() => setView(btn.dataset.view)));
document.querySelectorAll('#period button').forEach(btn => btn.addEventListener('click',() => {
    period = Number(btn.dataset.seconds);
    document.querySelectorAll('#period button').forEach(b => b.setAttribute('aria-pressed',String(b===btn)));
    subscribe();
}));
$('#pause').addEventListener('click',() => {
    if (paused) {subscribe();return;}
    paused=true;
    stopMotion();
    version++;
    worker.postMessage(null);
    updateStatus();
});
$('#close').addEventListener('click',() => selectProcess(null));
$('#allDisks').addEventListener('click',() => openResource('hdd'));
archive.addEventListener('change',() => {
    sortKey=archive.checked?'Last':'CPU';
    descending=true;
    $('#list').scrollTop=0;
    selectProcess(null);
});
search.addEventListener('input',() => {collapsedSearchGroups.clear();$('#list').scrollTop=0;renderTable();});
$('#list').addEventListener('scroll',renderVisibleRows,{passive:true});
body.addEventListener('pointerdown',() => {
    frozenOrder=new Map(matchingRows.map((p,i) => [identity(p),i]));
});
for (const event of ['pointerup','pointercancel','blur']) window.addEventListener(event,() => {frozenOrder=null;});
window.addEventListener('resize',() => {renderVisibleRows();refreshCharts();});
window.addEventListener('pageshow',event => {if (event.persisted && paused === false) subscribe();});
window.addEventListener('pagehide',() => worker.postMessage(null));
subscribe();
