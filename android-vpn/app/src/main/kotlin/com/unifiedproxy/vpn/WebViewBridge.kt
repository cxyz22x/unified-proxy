package com.unifiedproxy.vpn

import android.content.Context
import android.util.Log
import android.webkit.JavascriptInterface
import android.webkit.WebView
import android.webkit.WebViewClient
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.await
import kotlinx.coroutines.resumeWithException
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.tasks.await
import kotlinx.coroutines.tasks.tasks

/**
 * WebViewBridge - Manages WebView for JavaScript execution on Android
 * Used for WAF token extraction and hCaptcha hsw.js proof-of-work solving
 */
class WebViewBridge(private val context: Context) {
    private val TAG = "WebViewBridge"
    private val webView: WebView
    private val resultCallbacks = mutableMapOf<Int, (String) -> Unit>()
    private var nextCallbackId = 0
    private var scriptsLoaded = false
    
    init {
        webView = WebView(context.applicationContext).apply {
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.databaseEnabled = true
            settings.setSupportMultipleWindows(false)
            settings.javaScriptCanOpenWindowsAutomatically = false
            settings.mediaPlaybackRequiresUserGesture = false
            
                // Enable remote debugging for development (BuildConfig may not be available in CI)
                try {
                    val debugField = Class.forName("com.unifiedproxy.vpn.BuildConfig").getField("DEBUG")
                    if (debugField.getBoolean(null)) {
                        WebView.setWebContentsDebuggingEnabled(true)
                    }
                } catch (e: Exception) {
                    // BuildConfig not available or DEBUG not found - skip
            }
            
            webViewClient = WebViewClient()
            
            // Add JavaScript interface for callbacks
            addJavascriptInterface(WebAppInterface(), "AndroidBridge")
        }
        
        // Load initial HTML with JavaScript environment
        loadInitialScript()
    }
    
    private fun loadInitialScript() {
        val html = """
            <!DOCTYPE html>
            <html>
            <head>
                <meta charset="utf-8">
                <script>
                    // Polyfill for atob/btoa
                    window.atob = function(str) {
                        return AndroidBridge.atob(str);
                    };
                    window.btoa = function(str) {
                        return AndroidBridge.btoa(str);
                    };
                    
                    // Promise polyfill for async operations
                    window.Promise = window.Promise || function(executor) {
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
                    
                    // Module system for hsw
                    window.module = { exports: null };
                    
                    // Global callback for async results
                    window.__androidCallback = function(callbackId, result) {
                        AndroidBridge.onCallback(callbackId, JSON.stringify(result));
                    };
                    window.__androidError = function(callbackId, error) {
                        AndroidBridge.onError(callbackId, error);
                    };
                </script>
            </head>
            <body></body>
            </html>
        """.trimIndent()
        
        webView.loadDataWithBaseURL("https://newassets.hcaptcha.com/", html, "text/html", "UTF-8", null)
    }
    
    inner class WebAppInterface {
        @JavascriptInterface
        fun atob(str: String): String {
            return String(android.util.Base64.decode(str, android.util.Base64.DEFAULT))
        }
        
        @JavascriptInterface
        fun btoa(str: String): String {
            return android.util.Base64.encodeToString(str.toByteArray(), android.util.Base64.DEFAULT)
        }
        
        @JavascriptInterface
        fun onCallback(callbackId: Int, result: String) {
            val callback = resultCallbacks.remove(callbackId)
            callback?.invoke(result)
        }
        
        @JavascriptInterface
        fun onError(callbackId: Int, error: String) {
            val callback = resultCallbacks.remove(callbackId)
            callback?.invoke("ERROR:$error")
        }
    }
    
    /**
     * Load JavaScript assets (extract.js, hsw_shim.js, hsw_bundle.js)
     */
    fun loadAssets(): Boolean {
        if (scriptsLoaded) return true
        
        return try {
            // Load extract.js (waftoken extractor)
            val extractJS = context.assets.open("js/extract.js").bufferedReader().readText()
            webView.post { webView.evaluateJavascript(extractJS, null) }
            
            // Load hsw_shim.js
            val hswShimJS = context.assets.open("js/hsw_shim.js").bufferedReader().readText()
            webView.post { webView.evaluateJavascript(hswShimJS, null) }
            
            // Load hsw_bundle.js
            val hswBundleJS = context.assets.open("js/hsw_bundle.js").bufferedReader().readText()
            webView.post { webView.evaluateJavascript(hswBundleJS, null) }
            
            scriptsLoaded = true
            Log.d(TAG, "JavaScript assets loaded successfully")
            true
        } catch (e: Exception) {
            Log.e(TAG, "Failed to load JavaScript assets", e)
            false
        }
    }
    
    /**
     * Evaluate a JavaScript script and return the result as JSON string
     */
    fun evaluateScript(script: String): String {
        val callbackId = nextCallbackId++
        return CoroutineScope(Dispatchers.IO).launch {
                val result = suspendCancellableCoroutine<String> { cont ->
                        resultCallbacks[callbackId] = { res ->
                            if (res.startsWith("ERROR:")) {
                                cont.resumeWithException(Exception(res.substring(6)))
                            } else {
                                cont.resume(res)
                            }
                    }
                    } onCancellation {
                        resultCallbacks.remove(callbackId)
                }
                
                // Inject callback into script
                val wrappedScript = """
                    (function() {
                        try {
                            var result = $script;
                            if (result instanceof Promise) {
                                result.then(
                                    function(v) { window.__androidCallback($callbackId, v); },
                                    function(e) { window.__androidError($callbackId, e.toString()); }
                                );
                            } else {
                                window.__androidCallback($callbackId, result);
                            }
                        } catch (e) {
                            window.__androidError($callbackId, e.toString());
                        }
                    })();
                """.trimIndent()
                
                webView.post { webView.evaluateJavascript(wrappedScript, null) }
            }.await()
            result
        }.await()
    }
    
    /**
     * Call a JavaScript function with arguments
     */
    fun callFunction(name: String, args: Array<String>): String {
        val callbackId = nextCallbackId++
        return CoroutineScope(Dispatchers.IO).launch {
                val result = suspendCancellableCoroutine<String> { cont ->
                        resultCallbacks[callbackId] = { res ->
                            if (res.startsWith("ERROR:")) {
                                cont.resumeWithException(Exception(res.substring(6)))
                            } else {
                                cont.resume(res)
                            }
                    }
                    } onCancellation {
                        resultCallbacks.remove(callbackId)
                }
                
                val argsJson = args.joinToString(", ") { "\"${it.replace("\"", "\\\"")}\"" }
                val wrappedScript = """
                    (function() {
                        try {
                            var fn = $name;
                            if (typeof fn === 'function') {
                                var result = fn($argsJson);
                                if (result instanceof Promise) {
                                    result.then(
                                        function(v) { window.__androidCallback($callbackId, v); },
                                        function(e) { window.__androidError($callbackId, e.toString()); }
                                    );
                                } else {
                                    window.__androidCallback($callbackId, result);
                                }
                            } else {
                                window.__androidError($callbackId, "Function not found: $name");
                            }
                        } catch (e) {
                            window.__androidError($callbackId, e.toString());
                        }
                    })();
                """.trimIndent()
                
                webView.post { webView.evaluateJavascript(wrappedScript, null) }
            }.await()
            result
        }.await()
    }
    
    /**
     * Load a script into the WebView (for waftoken extractor, hsw shim, hsw bundle)
     */
    fun loadScript(script: String): Boolean {
        return try {
            webView.post { webView.evaluateJavascript(script, null) }
            true
        } catch (e: Exception) {
            Log.e(TAG, "Failed to load script", e)
            false
        }
    }
    
    /**
     * Close the WebView and clean up
     */
    fun close() {
        webView.post {
            webView.destroy()
        }
        resultCallbacks.clear()
    }
    
    companion object {
        @JvmStatic
        fun init(context: Context): WebViewBridge {
            return WebViewBridge(context)
        }
    }
}