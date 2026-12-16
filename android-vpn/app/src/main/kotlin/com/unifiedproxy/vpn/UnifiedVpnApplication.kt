package com.unifiedproxy.vpn

import android.app.Application
import android.util.Log
import dagger.hilt.android.HiltAndroidApp

@HiltAndroidApp
class UnifiedVpnApplication : Application() {
    companion object {
        private const val TAG = "UnifiedVpnApp"
    }

    override fun onCreate() {
        super.onCreate()
        Log.d(TAG, "UnifiedVpnApplication onCreate - loading native library")
        
        // Load the unified proxy native library
        System.loadLibrary("unified_proxy")
        System.loadLibrary("webview_bridge")
        
        // Initialize WebView bridge for NVIDIA hCaptcha/WAF support
        val success = UnifiedNativeBridge.initWebViewBridge(this)
        Log.d(TAG, "WebView bridge initialization: $success")
    }
}