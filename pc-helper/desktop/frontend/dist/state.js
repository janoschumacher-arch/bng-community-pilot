(function (root, factory) {
  "use strict";
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  root.BngClientState = api;
})(typeof globalThis !== "undefined" ? globalThis : this, function () {
  "use strict";

  // One gate orders both RPC results and client:snapshot events. Invalid or
  // older snapshots never reach the renderer; equal revisions are idempotent.
  function createStateGate(apply) {
    let lastRevision = -1;
    return {
      accept(snapshot) {
        if (!snapshot || !Number.isSafeInteger(snapshot.revision) || snapshot.revision < 0) return false;
        if (snapshot.revision < lastRevision) return false;
        lastRevision = snapshot.revision;
        apply(snapshot);
        return true;
      },
      revision() {
        return lastRevision;
      }
    };
  }

  return { createStateGate };
});
