function delay(ms, signal) {
    return new Promise(resolve => {
        if (signal.aborted) return resolve();
        const done = () => {
            clearTimeout(timer);
            signal.removeEventListener('abort', done);
            resolve();
        };
        const timer = setTimeout(done, ms);
        signal.addEventListener('abort', done, { once: true });
    });
}

// Successful empty lyrics (including instrumental and Bilibili) are terminal.
export async function loadLyrics(fetchLyrics, signal, backoff = [800, 2200]) {
    for (let attempt = 0; !signal.aborted; attempt++) {
        try {
            return await fetchLyrics(signal);
        } catch (error) {
            if (signal.aborted) return;
            const status = error?.response?.status;
            const transient = !status || status === 408 || status === 429 || status >= 500;
            if (!transient || attempt >= backoff.length) throw error;
            await delay(backoff[attempt], signal);
        }
    }
}
