package com.unifiedproxy.vpn

import android.app.Application
import android.util.Log

class UnifiedVpnApplication : Application() {
    companion object {
        private const val TAG = "UnifiedVpnApp"
    }

    override fun onCreate() {
        super.onCreate()
        Log.d(TAG, "UnifiedVpnApplication onCreate - loading native library")
        
        // Load the unified proxy native library
        System.loadLibrary("unified_proxy")
    }
}