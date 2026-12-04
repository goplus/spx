// Keep callback IDs unique across calls and manager replacements in this window.
let nextWorkerCallbackId = 0;

// PThread Worker 消息管理器类
class WorkerMessageManager {
    constructor() {
        this.pthreads = null;
        this.workerMessageId = 0;
        this.bindMainCallHandler();
    }

    setPThreads(pthreads) {
        this.pthreads = pthreads;
    }

    // === PThread Worker message sending related methods ===
    bindMainThreadCallbacks(engine) {
        engine.rtenv["_spxOnMainCall"] = window._spxOnMainCall
    }

    callWorkerProjectDataUpdate(projectData, assetURLs) {
        return this.postMessageToWorkers({
            cmd: 'projectDataUpdate',
            data: projectData,
            gameAssetURLs: assetURLs,
            timestamp: Date.now()
        });
    }

    callWorkerFunction(funcName, ...args) {
        return this.postMessageToWorkers({
            cmd: 'customCall',
            data: { funcName, args: this.processArguments(...args) },
            timestamp: Date.now()
        });
    }

    bindMainCallHandler() {
        window._spxMainCalls = {}
        window._spxOnMainCall = function (funcName, ...args) {
            const callbacks = window._spxMainCalls;
            const registered = Object.prototype.hasOwnProperty.call(callbacks, funcName);
            const callback = registered ? callbacks[funcName] : window[funcName];
            if (callback != null) {
                callback(...args);
            } else if (!registered) {
                console.error("no such function: ", funcName);
            }
        }
    }

    // process arguments, auto convert function to main thread callback
    processArguments(...args) {

        const processedArgs = [];
        for (let arg of args) {
            if (typeof arg === 'function') {
                // generate unique callback name
                const callbackName = `_onSpxCall_${nextWorkerCallbackId++}`;

                // register callback function
                this.registerWorkerCallback(callbackName, arg);

                // replace with main thread callback identifier
                processedArgs.push("_SPX_CALLBACK_FUNC_", callbackName);
            } else {
                processedArgs.push(arg);
            }
        }

        return processedArgs;
    }

    // register worker callback function
    registerWorkerCallback(callbackName, userFunction) {
        const callbacks = window._spxMainCalls;
        // create callback handler function
        callbacks[callbackName] = async (requestId, ...args) => {
            let errorMsg = null;
            let result = null;

            try {
                if (userFunction) {
                    result = userFunction(...args);
                    // if return Promise, wait for it to complete
                    if (result && typeof result.then === 'function') {
                        result = await result;
                    }
                } else {
                    errorMsg = `No function registered for ${callbackName}`;
                }
            } catch (error) {
                console.error(`Error in ${callbackName}:`, error);
                errorMsg = error.message;
            }

            // Rebinding clears subscriptions, including their pending responses.
            if (window._spxMainCalls !== callbacks) {
                return;
            }

            // send response to worker
            this.postMessageToWorkers({
                cmd: 'callResponse',
                responseId: requestId,
                result: result,
                error: errorMsg
            });
        };
    }

    postMessageToWorkers(message, transferList = null, cloneForEach = false) {
        const workers = this.pthreads ? [...this.pthreads.runningWorkers] : [];
        let successCount = 0;

        workers.forEach((worker, index) => {
            try {
                if (worker && typeof worker.postMessage === 'function') {
                    // Adds unique identifier and target info to each message
                    const enhancedMessage = {
                        ...message,
                        _gameRunnerMessageId: ++this.workerMessageId,
                        _targetWorkerIndex: index,
                        _timestamp: Date.now()
                    };

                    // Special handling required when cloning data or using transferList
                    if (transferList && cloneForEach && message.data && message.data.buffer) {
                        const clonedData = new Uint8Array(message.data);
                        enhancedMessage.data = clonedData;
                        worker.postMessage(enhancedMessage, [clonedData.buffer]);
                    } else {
                        worker.postMessage(enhancedMessage);
                    }

                    successCount++;
                } else {
                    console.warn(`Worker ${index} is invalid or does not have postMessage method`);
                }
            } catch (error) {
                console.error(`Failed to send message to worker ${index}:`, error);
            }
        });

        return { successCount, errorCount: workers.length - successCount, totalWorkers: workers.length };
    }
}

// export WorkerMessageManager to global
globalThis.WorkerMessageManager = WorkerMessageManager;
