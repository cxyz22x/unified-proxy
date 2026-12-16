// hsw_shim.js - Shim for hCaptcha hsw.js proof-of-work solver
// Runs inside Android WebView. Provides a compatible interface for hsw bundles.

(function () {
    // Polyfill for atob/btoa if not available
    if (typeof window.atob === 'undefined') {
        window.atob = function(str) {
            return AndroidBridge.atob(str);
        };
    }
    if (typeof window.btoa === 'undefined') {
        window.btoa = function(str) {
            return AndroidBridge.btoa(str);
        };
    }

    // Polyfill for Uint8Array if not available
    if (typeof window.Uint8Array === 'undefined') {
        window.Uint8Array = function(length) {
            var arr = new Array(length);
            for (var i = 0; i < length; i++) arr[i] = 0;
            arr.subarray = function(begin, end) {
                return this.slice(begin, end);
            };
            return arr;
        };
    }

    // Polyfill for Promise
    if (typeof window.Promise === 'undefined') {
        window.Promise = function(executor) {
            var self = this;
            self.state = 'pending';
            self.value = null;
            self.handlers = [];

            function resolve(value) {
                if (self.state === 'pending') {
                    self.state = 'fulfilled';
                    self.value = value;
                    self.handlers.forEach(function(h) { h.onFulfilled(value); });
                }
            }
            function reject(reason) {
                if (self.state === 'pending') {
                    self.state = 'rejected';
                    self.value = reason;
                    self.handlers.forEach(function(h) { h.onRejected(reason); });
                }
            }
            try {
                executor(resolve, reject);
            } catch (e) {
                reject(e);
            }
        };
        window.Promise.resolve = function(value) {
            return new window.Promise(function(resolve) { resolve(value); });
        };
        window.Promise.reject = function(reason) {
            return new window.Promise(function(_, reject) { reject(reason); });
        };
    }

    // Module system shim
    window.module = { exports: null };

    // Global require function for compatibility
    if (typeof window.require === 'undefined') {
        window.require = function(name) {
            if (name === 'crypto' || name === 'buffer') {
                return {};
            }
            return null;
        };
    }

    // Global window.hsw function that will be replaced by the actual bundle
    window.hsw = function(mode, data) {
        return window.Promise.reject(new Error('hsw bundle not loaded'));
    };

    // Crypto adapter for hsw
    window.__hccrypto = function(mode, b64) {
        return window.hsw(mode, b64);
    };

    // Expose for external access
    window.__hswShimLoaded = true;
})();