package websource

import "fmt"

// BridgePreludeJS returns the JavaScript bridge injected BEFORE any page script runs.
// It exposes `window.pvv.onUpdate(fn)`, `window.pvv.onTrigger(fn)`, `window.pvv.emit(event, payload)`,
// and `window.pvv.frameReady()`.
// When deterministic == true, it hijacks `requestAnimationFrame`, `performance.now()`, and `Date.now()`
// so offline exports step exact virtual frame timestamps without dropped frames or drift!
func BridgePreludeJS(deterministic bool) string {
	detFlag := "false"
	if deterministic {
		detFlag = "true"
	}
	return fmt.Sprintf(`(function(){
  if (window.__pvvInstalled) return;
  window.__pvvInstalled = true;

  var DETERMINISTIC = %s;
  var virtualTimeMS = 0;
  var baseEpochMS = 1700000000000;
  var nextRafId = 1;
  var rafQueue = [];
  var updateHandlers = [];
  var triggerHandlers = [];
  var emittedEvents = [];
  var pendingReadyResolve = null;
  var explicitReadyMode = false;

  if (DETERMINISTIC) {
    var origPerfNow = performance.now.bind(performance);
    performance.now = function() { return virtualTimeMS; };
    Date.now = function() { return baseEpochMS + Math.floor(virtualTimeMS); };
    window.requestAnimationFrame = function(cb) {
      var id = nextRafId++;
      rafQueue.push({ id: id, cb: cb });
      return id;
    };
    window.cancelAnimationFrame = function(id) {
      rafQueue = rafQueue.filter(function(item) { return item.id !== id; });
    };
  }

  window.pvv = {
    mode: DETERMINISTIC ? "deterministic" : "realtime",
    onUpdate: function(fn) {
      if (typeof fn === "function") updateHandlers.push(fn);
    },
    onTrigger: function(fn) {
      if (typeof fn === "function") triggerHandlers.push(fn);
    },
    emit: function(event, payload) {
      emittedEvents.push({ event: String(event || ""), payload: payload === undefined ? null : payload });
    },
    requireFrameReady: function(enable) {
      explicitReadyMode = enable !== false;
    },
    frameReady: function() {
      if (pendingReadyResolve) {
        var r = pendingReadyResolve;
        pendingReadyResolve = null;
        r(true);
      }
    },
    _dispatchTrigger: function(id) {
      for (var i = 0; i < triggerHandlers.length; i++) {
        try { triggerHandlers[i](id); } catch (e) {}
      }
      var ev = emittedEvents.slice();
      emittedEvents.length = 0;
      return ev;
    },
    _stepFrame: function(params, frame, timeSec) {
      virtualTimeMS = (Number(timeSec) || 0) * 1000.0;
      var readyPromise = null;
      if (explicitReadyMode) {
        readyPromise = new Promise(function(resolve) { pendingReadyResolve = resolve; });
      }
      for (var i = 0; i < updateHandlers.length; i++) {
        try { updateHandlers[i](params || {}, Number(frame) || 0, Number(timeSec) || 0); } catch (e) {}
      }
      if (DETERMINISTIC && rafQueue.length > 0) {
        var batch = rafQueue.slice();
        rafQueue.length = 0;
        for (var j = 0; j < batch.length; j++) {
          try { batch[j].cb(virtualTimeMS); } catch (e) {}
        }
      }
      var finish = function() {
        var ev = emittedEvents.slice();
        emittedEvents.length = 0;
        return ev;
      };
      if (readyPromise) {
        return readyPromise.then(finish);
      }
      return Promise.resolve().then(finish);
    }
  };
})();`, detFlag)
}
