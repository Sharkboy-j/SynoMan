'use strict';

let current, intervalVersion = 0;
self.onmessage = ({data: query}) => {
    if (query?.SetIntervalMS != null) {
        changeInterval(query.SetIntervalMS);
        return;
    }
    current?.abort();
    current = new AbortController();
    if (query) poll(query, current.signal);
};

async function request(query,signal) {
    const response = await fetch('api.cgi', {
        method:'POST',signal,
        headers:{'Content-Type':'application/json','X-Task-Manager':'1'},
        body:JSON.stringify(query)
    });
    if (response.status === 403 || response.redirected) throw new Error('auth');
    if (response.ok === false) throw new Error('offline');
    const snapshot = await response.json();
    if (snapshot.Error) throw new Error(snapshot.Error);
    return snapshot;
}

// Интервал общий для NAS. Обычный опрос из других окон не должен перезаписывать выбор.
async function changeInterval(ms) {
    try {
        const reply = await request({SetIntervalMS:ms},AbortSignal.timeout(10000));
        if (reply.IntervalMS !== ms) throw new Error('interval');
        intervalVersion++;
        self.postMessage({intervalMS:ms});
    } catch {
        self.postMessage({intervalMS:null});
    }
}

async function poll(query, signal) {
    let after = 0;
    while (signal.aborted === false) {
        const deadline = new AbortController();
        const abort = () => deadline.abort();
        signal.addEventListener('abort', abort);
        const timer = setTimeout(abort, 15000);
        try {
            const requestedVersion = intervalVersion;
            const snapshot = await request({...query,After:after},deadline.signal);
            // Срез в пути мог быть сформирован ещё до подтверждения настройки.
            if (requestedVersion !== intervalVersion) delete snapshot.IntervalMS;
            if (snapshot.Points?.length > 0) {
                after = snapshot.Points.at(-1).T;
                if (signal.aborted === false) self.postMessage({snapshot, version: query.version});
            } else {
                throw new Error('offline');
            }
        } catch (error) {
            if (signal.aborted) return;
            const auth = error.message === 'auth';
            self.postMessage({error: auth ? 'auth' : 'offline', version: query.version});
            await new Promise(resolve => setTimeout(resolve, auth ? 10000 : 2500));
        } finally {
            clearTimeout(timer);
            signal.removeEventListener('abort', abort);
        }
    }
}
