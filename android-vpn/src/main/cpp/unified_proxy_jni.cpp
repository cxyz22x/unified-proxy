#include <jni.h>
#include <string>
#include <android/log.h>
#include <android/asset_manager.h>
#include <android/asset_manager_jni.h>

#define LOG_TAG "UnifiedProxyJNI"
#define LOGD(...) __android_log_print(ANDROID_LOG_DEBUG, LOG_TAG, __VA_ARGS__)
#define LOGE(...) __android_log_print(ANDROID_LOG_ERROR, LOG_TAG, __VA_ARGS__)

// Forward declarations from unified proxy
extern "C" {
    const char* unified_proxy_init(const char* backend_name, const char* config_json);
    const char* unified_proxy_chat_completion(const char* request_json);
    const char* unified_proxy_list_models();
    const char* unified_proxy_health_check();
    const char* unified_proxy_shutdown();
    void unified_proxy_free_string(const char* ptr);
    
    // V2-TUN specific
    const char* v2tun_setup(int mtu, const char* addresses, const char* dns, const char* allowed, const char* blocked);
    const char* v2tun_configure_proxy(const char* proxy_json);
    const char* v2tun_get_stats();
    const char* v2tun_stop();
}

static JavaVM* g_jvm = nullptr;
static jobject g_asset_manager = nullptr;

extern "C" JNIEXPORT jint JNICALL JNI_OnLoad(JavaVM* vm, void* reserved) {
    g_jvm = vm;
    LOGD("JNI_OnLoad called");
    return JNI_VERSION_1_6;
}

extern "C" JNIEXPORT void JNICALL JNI_OnUnload(JavaVM* vm, void* reserved) {
    g_jvm = nullptr;
    LOGD("JNI_OnUnload called");
}

// Helper to get JNIEnv
static JNIEnv* getEnv() {
    JNIEnv* env = nullptr;
    if (g_jvm->GetEnv(reinterpret_cast<void**>(&env), JNI_VERSION_1_6) != JNI_OK) {
        if (g_jvm->AttachCurrentThread(&env, nullptr) != JNI_OK) {
            return nullptr;
        }
    }
    return env;
}

// Helper to convert jstring to std::string
static std::string jstringToString(JNIEnv* env, jstring jstr) {
    if (!jstr) return "";
    const char* chars = env->GetStringUTFChars(jstr, nullptr);
    std::string result(chars);
    env->ReleaseStringUTFChars(jstr, chars);
    return result;
}

// Helper to convert std::string to jstring
static jstring stringToJstring(JNIEnv* env, const std::string& str) {
    return env->NewStringUTF(str.c_str());
}

// Helper to call native function and convert result
static jstring callNative(JNIEnv* env, const char* (*func)(const char*), const std::string& input) {
    const char* result = func(input.c_str());
    if (!result) return env->NewStringUTF("");
    jstring jresult = env->NewStringUTF(result);
    unified_proxy_free_string(result);
    return jresult;
}

static jstring callNativeNoArg(JNIEnv* env, const char* (*func)()) {
    const char* result = func();
    if (!result) return env->NewStringUTF("");
    jstring jresult = env->NewStringUTF(result);
    unified_proxy_free_string(result);
    return jresult;
}

// ========================================================================
// Unified Proxy JNI Exports
// ========================================================================

extern "C" JNIEXPORT jstring JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_init(
    JNIEnv* env, jclass clazz, jstring backendName, jstring configJson) {
    
    std::string backend = jstringToString(env, backendName);
    std::string config = jstringToString(env, configJson);
    
    LOGD("Initializing backend: %s", backend.c_str());
    
    const char* result = unified_proxy_init(backend.c_str(), config.c_str());
    if (!result) return env->NewStringUTF("");
    
    jstring jresult = env->NewStringUTF(result);
    unified_proxy_free_string(result);
    return jresult;
}

extern "C" JNIEXPORT jstring JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_chatCompletion(
    JNIEnv* env, jclass clazz, jstring requestJson) {
    
    return callNative(env, unified_proxy_chat_completion, jstringToString(env, requestJson));
}

extern "C" JNIEXPORT jstring JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_listModels(
    JNIEnv* env, jclass clazz) {
    
    return callNativeNoArg(env, unified_proxy_list_models);
}

extern "C" JNIEXPORT jstring JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_healthCheck(
    JNIEnv* env, jclass clazz) {
    
    return callNativeNoArg(env, unified_proxy_health_check);
}

extern "C" JNIEXPORT jstring JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_shutdown(
    JNIEnv* env, jclass clazz) {
    
    return callNativeNoArg(env, unified_proxy_shutdown);
}

extern "C" JNIEXPORT void JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_freeString(
    JNIEnv* env, jclass clazz, jlong ptr) {
    
    unified_proxy_free_string(reinterpret_cast<const char*>(ptr));
}

// ========================================================================
// V2-TUN JNI Exports
// ========================================================================

extern "C" JNIEXPORT jstring JNICALL
Java_com_unifiedproxy_vpn_V2TunNative_setup(
    JNIEnv* env, jclass clazz, jint mtu, jstring addresses, jstring dns, 
    jstring allowed, jstring blocked) {
    
    std::string addr = jstringToString(env, addresses);
    std::string dnsStr = jstringToString(env, dns);
    std::string allowedStr = jstringToString(env, allowed);
    std::string blockedStr = jstringToString(env, blocked);
    
    LOGD("V2TUN setup: mtu=%d, addr=%s, dns=%s", mtu, addr.c_str(), dnsStr.c_str());
    
    const char* result = v2tun_setup(mtu, addr.c_str(), dnsStr.c_str(), 
                                     allowedStr.c_str(), blockedStr.c_str());
    if (!result) return env->NewStringUTF("");
    
    jstring jresult = env->NewStringUTF(result);
    unified_proxy_free_string(result);
    return jresult;
}

extern "C" JNIEXPORT jstring JNICALL
Java_com_unifiedproxy_vpn_V2TunNative_configureProxy(
    JNIEnv* env, jclass clazz, jstring proxyJson) {
    
    return callNative(env, v2tun_configure_proxy, jstringToString(env, proxyJson));
}

extern "C" JNIEXPORT jstring JNICALL
Java_com_unifiedproxy_vpn_V2TunNative_getStats(
    JNIEnv* env, jclass clazz) {
    
    return callNativeNoArg(env, v2tun_get_stats);
}

extern "C" JNIEXPORT jstring JNICALL
Java_com_unifiedproxy_vpn_V2TunNative_stop(
    JNIEnv* env, jclass clazz) {
    
    return callNativeNoArg(env, v2tun_stop);
}

extern "C" JNIEXPORT void JNICALL
Java_com_unifiedproxy_vpn_V2TunNative_freeString(
    JNIEnv* env, jclass clazz, jlong ptr) {
    
    unified_proxy_free_string(reinterpret_cast<const char*>(ptr));
}

// ========================================================================
// Asset Manager for config loading
// ========================================================================

extern "C" JNIEXPORT void JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_setAssetManager(
    JNIEnv* env, jclass clazz, jobject assetManager) {
    
    if (g_asset_manager) {
        env->DeleteGlobalRef(g_asset_manager);
    }
    g_asset_manager = env->NewGlobalRef(assetManager);
    LOGD("Asset manager set");
}

extern "C" JNIEXPORT jstring JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_loadAsset(
    JNIEnv* env, jclass clazz, jstring assetPath) {
    
    if (!g_asset_manager) {
        return env->NewStringUTF("{\"error\":\"Asset manager not set\"}");
    }
    
    std::string path = jstringToString(env, assetPath);
    AAssetManager* mgr = AAssetManager_fromJava(env, g_asset_manager);
    if (!mgr) {
        return env->NewStringUTF("{\"error\":\"Failed to get asset manager\"}");
    }
    
    AAsset* asset = AAssetManager_open(mgr, path.c_str(), AASSET_MODE_BUFFER);
    if (!asset) {
        return env->NewStringUTF("{\"error\":\"Asset not found: " + path + "\"}");
    }
    
    off_t length = AAsset_getLength(asset);
    std::string buffer(length, '\0');
    AAsset_read(asset, &buffer[0], length);
    AAsset_close(asset);
    
    return env->NewStringUTF(buffer.c_str());
}