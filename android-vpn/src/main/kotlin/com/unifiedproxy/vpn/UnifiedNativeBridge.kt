package com.unifiedproxy.vpn

import android.content.Context
import android.util.Log

/**
 * Unified Native Bridge - JNI interface for unified proxy and V2-TUN
 */
object UnifiedNativeBridge {
    private const val TAG = "UnifiedNativeBridge"
    
    init {
        // Library loaded in Application.onCreate()
    }
    
    // ========================================================================
    // Unified Proxy Functions
    // ========================================================================
    
    @JvmStatic
    external fun init(backendName: String, configJson: String): String
    
    @JvmStatic
    external fun chatCompletion(requestJson: String): String
    
    @JvmStatic
    external fun listModels(): String
    
    @JvmStatic
    external fun healthCheck(): String
    
    @JvmStatic
    external fun shutdown(): String
    
    @JvmStatic
    external fun freeString(ptr: Long)
    
    @JvmStatic
    external fun setAssetManager(assetManager: android.content.res.AssetManager)
    
    @JvmStatic
    external fun loadAsset(assetPath: String): String
    
    // ========================================================================
    // V2-TUN Functions
    // ========================================================================
    
    @JvmStatic
    external fun v2tunSetup(mtu: Int, addresses: String, dns: String, allowed: String, blocked: String): String
    
    @JvmStatic
    external fun v2tunConfigureProxy(proxyJson: String): String
    
    @JvmStatic
    external fun v2tunGetStats(): String
    
    @JvmStatic
    external fun v2tunStop(): String
    
    // ========================================================================
    // Helper Functions
    // ========================================================================
    
    fun initBackend(backend: String, config: String = "{}"): Boolean {
        val result = init(backend, config)
        Log.d(TAG, "Init $backend: $result")
        return !result.contains("error", ignoreCase = true)
    }
    
    fun chatCompletionSync(request: String): String {
        return chatCompletion(request)
    }
    
    fun listModelsSync(): String {
        return listModels()
    }
    
    fun healthCheckSync(): String {
        return healthCheck()
    }
    
    fun shutdownSync(): String {
        return shutdown()
    }
}