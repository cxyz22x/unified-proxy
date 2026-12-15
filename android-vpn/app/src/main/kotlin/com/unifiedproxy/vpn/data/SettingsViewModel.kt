package com.unifiedproxy.vpn.data

import android.app.Application
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.MutableLiveData
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.viewModelScope
import com.unifiedproxy.vpn.UnifiedNativeBridge
import com.unifiedproxy.vpn.ProxyConfig
import kotlinx.coroutines.launch
import kotlinx.serialization.decodeFromString
import kotlinx.serialization.json.Json
import kotlinx.serialization.typeOf

class SettingsViewModel(application: Application, private val repository: SettingsRepository) : AndroidViewModel(application) {
    
    // Backend selection
    val selectedBackend = MutableLiveData<String>("vpn")
    
    // VPN settings
    val autoConnect = MutableLiveData<Boolean>(repository.getAutoConnect())
    val routeMode = MutableLiveData<String>(repository.getRouteMode())
    
    // Proxy list
    val proxyList = MutableLiveData<List<ProxyConfig>>(emptyList())
    val selectedProxy = MutableLiveData<ProxyConfig?>(repository.getSelectedProxy())
    
    init {
        loadProxies()
    }
    
    fun setSelectedBackend(backend: String) {
        selectedBackend.value = backend
        repository.saveSelectedBackend(backend)
    }
    
    fun setAutoConnect(enabled: Boolean) {
        autoConnect.value = enabled
        repository.saveAutoConnect(enabled)
    }
    
    fun setRouteMode(mode: String) {
        routeMode.value = mode
        repository.saveRouteMode(mode)
    }
    
    fun setSelectedProxy(proxy: ProxyConfig?) {
        selectedProxy.value = proxy
        if (proxy != null) {
            repository.saveSelectedProxy(proxy)
            // Apply to native VPN
            UnifiedNativeBridge.v2tunConfigureProxy(proxy.toJson())
        }
    }
    
    fun getSelectedProxy(): ProxyConfig? {
        return selectedProxy.value
    }
    
    fun refreshProxies() {
        viewModelScope.launch {
            val proxies = repository.fetchProxies()
            proxyList.postValue(proxies)
        }
    }
    
    private fun loadProxies() {
        viewModelScope.launch {
            val proxies = repository.loadProxies()
            proxyList.postValue(proxies)
        }
    }
    
    class Factory(private val application: Application, private val repository: SettingsRepository) : ViewModelProvider.Factory {
        @Suppress("UNCHECKED_CAST")
        override fun <T : androidx.lifecycle.ViewModel> create(modelClass: Class<T>): T {
            return SettingsViewModel(
                    application = application,
                repository = repository
            ) as T
        }
    }
}

class SettingsRepository(private val context: android.content.Context) {
    companion object {
        private const val PREFS_NAME = "unified_proxy_settings"
        private const val KEY_AUTO_CONNECT = "auto_connect"
        private const val KEY_ROUTE_MODE = "route_mode"
        private const val KEY_SELECTED_BACKEND = "selected_backend"
        private const val KEY_SELECTED_PROXY = "selected_proxy"
        private const val KEY_PROXY_LIST = "proxy_list"
    }
    
    private val prefs = context.getSharedPreferences(PREFS_NAME, android.content.Context.MODE_PRIVATE)
    private val json = kotlinx.serialization.json.Json { ignoreUnknownKeys = true }
    
    fun getAutoConnect(): Boolean = prefs.getBoolean(KEY_AUTO_CONNECT, false)
    
    fun saveAutoConnect(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_AUTO_CONNECT, enabled).apply()
    }
    
    fun getRouteMode(): String = prefs.getString(KEY_ROUTE_MODE, "system") ?: "system"
    
    fun saveRouteMode(mode: String) {
        prefs.edit().putString(KEY_ROUTE_MODE, mode).apply()
    }
    
    fun saveSelectedBackend(backend: String) {
        prefs.edit().putString(KEY_SELECTED_BACKEND, backend).apply()
    }
    
    fun getSelectedProxy(): ProxyConfig? {
        val jsonStr = prefs.getString(KEY_SELECTED_PROXY, null)
        return jsonStr?.let { json.decodeFromString(ProxyConfig.serializer(), it) }
    }
    
    fun saveSelectedProxy(proxy: ProxyConfig) {
        val jsonStr = json.encodeToString(ProxyConfig.serializer(), proxy)
        prefs.edit().putString(KEY_SELECTED_PROXY, jsonStr).apply()
    }
    
    fun loadProxies(): List<ProxyConfig> {
        val jsonStr = prefs.getString(KEY_PROXY_LIST, "[]")
        return json.decodeFromString(typeOf<List<ProxyConfig>>().serializer(), jsonStr)
    }
    
    fun saveProxies(proxies: List<ProxyConfig>) {
        val jsonStr = json.encodeToString(typeOf<List<ProxyConfig>>().serializer(), proxies)
        prefs.edit().putString(KEY_PROXY_LIST, jsonStr).apply()
    }
    
    fun fetchProxies(): List<ProxyConfig> {
        // This would call the native VPN backend to scrape proxies
        // For now return cached
        return loadProxies()
    }
}