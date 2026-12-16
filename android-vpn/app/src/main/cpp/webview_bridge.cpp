#include <jni.h>
#include <android/log.h>
#include <android/webkit/WebView.h>
#include <android/webkit/WebSettings.h>
#include <string>
#include <mutex>

#define LOG_TAG "UnifiedProxyWebView"
#define LOGD(...) __android_log_print(ANDROID_LOG_DEBUG, LOG_TAG, __VA_ARGS__)
#define LOGE(...) __android_log_print(ANDROID_LOG_ERROR, LOG_TAG, __VA_ARGS__)

static JavaVM* g_jvm = nullptr;
static jobject g_webview_bridge = nullptr;
static jclass g_webview_bridge_class = nullptr;
static std::mutex g_mutex;

// JNI_OnLoad to cache JavaVM
extern "C" JNIEXPORT jint JNICALL JNI_OnLoad(JavaVM* vm, void* reserved) {
    g_jvm = vm;
    JNIEnv* env;
    if (vm->GetEnv(reinterpret_cast<void**>(&env), JNI_VERSION_1_6) != JNI_OK) {
        return JNI_ERR;
    }
    
    // Find the WebViewBridge class
    jclass cls = env->FindClass("com/unifiedproxy/vpn/WebViewBridge");
    if (cls == nullptr) {
        LOGE("Failed to find WebViewBridge class");
        return JNI_ERR;
    }
    
    g_webview_bridge_class = static_cast<jclass>(env->NewGlobalRef(cls));
    env->DeleteLocalRef(cls);
    
    return JNI_VERSION_1_6;
}

// JNI_OnUnload to clean up
extern "C" JNIEXPORT void JNICALL JNI_OnUnload(JavaVM* vm, void* reserved) {
    JNIEnv* env;
    if (vm->GetEnv(reinterpret_cast<void**>(&env), JNI_VERSION_1_6) != JNI_OK) {
        return;
    }
    
    if (g_webview_bridge != nullptr) {
        env->DeleteGlobalRef(g_webview_bridge);
        g_webview_bridge = nullptr;
    }
    
    if (g_webview_bridge_class != nullptr) {
        env->DeleteGlobalRef(g_webview_bridge_class);
        g_webview_bridge_class = nullptr;
    }
    
    g_jvm = nullptr;
}

// Helper to get JNIEnv
static JNIEnv* getJNIEnv() {
    JNIEnv* env;
    if (g_jvm->GetEnv(reinterpret_cast<void**>(&env), JNI_VERSION_1_6) != JNI_OK) {
        if (g_jvm->AttachCurrentThread(&env, nullptr) != JNI_OK) {
            return nullptr;
        }
    }
    return env;
}

// Initialize WebView
extern "C" JNIEXPORT jboolean JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_initWebView(JNIEnv* env, jobject thiz, jobject context) {
    std::lock_guard<std::mutex> lock(g_mutex);
    
    if (g_webview_bridge != nullptr) {
        LOGD("WebView already initialized");
        return JNI_TRUE;
    }
    
    jclass bridge_class = env->FindClass("com/unifiedproxy/vpn/WebViewBridge");
    if (bridge_class == nullptr) {
        LOGE("Failed to find WebViewBridge class");
        return JNI_FALSE;
    }
    
    jmethodID constructor = env->GetMethodID(bridge_class, "<init>", "(Landroid/content/Context;)V");
    if (constructor == nullptr) {
        LOGE("Failed to find WebViewBridge constructor");
        env->DeleteLocalRef(bridge_class);
        return JNI_FALSE;
    }
    
    jobject bridge = env->NewObject(bridge_class, constructor, context);
    if (bridge == nullptr) {
        LOGE("Failed to create WebViewBridge instance");
        env->DeleteLocalRef(bridge_class);
        return JNI_FALSE;
    }
    
    g_webview_bridge = env->NewGlobalRef(bridge);
    g_webview_bridge_class = static_cast<jclass>(env->NewGlobalRef(bridge_class));
    
    // Load JavaScript assets
    jmethodID loadAssetsMethod = env->GetMethodID(bridge_class, "loadAssets", "()Z");
    if (loadAssetsMethod != nullptr) {
        jboolean result = env->CallBooleanMethod(g_webview_bridge, loadAssetsMethod);
        if (env->ExceptionCheck()) {
            env->ExceptionDescribe();
            env->ExceptionClear();
            LOGE("Failed to load JavaScript assets");
        } else if (result == JNI_TRUE) {
            LOGD("JavaScript assets loaded successfully");
        }
    }
    
    env->DeleteLocalRef(bridge);
    env->DeleteLocalRef(bridge_class);
    
    LOGD("WebView initialized successfully");
    return JNI_TRUE;
}

// Evaluate script in WebView
extern "C" JNIEXPORT jstring JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_evaluateScript(JNIEnv* env, jobject thiz, jstring script) {
    std::lock_guard<std::mutex> lock(g_mutex);
    
    if (g_webview_bridge == nullptr || g_webview_bridge_class == nullptr) {
        LOGE("WebView not initialized");
        return env->NewStringUTF("");
    }
    
    jmethodID method = env->GetMethodID(g_webview_bridge_class, "evaluateScript", "(Ljava/lang/String;)Ljava/lang/String;");
    if (method == nullptr) {
        LOGE("Failed to find evaluateScript method");
        return env->NewStringUTF("");
    }
    
    jstring result = static_cast<jstring>(env->CallObjectMethod(g_webview_bridge, method, script));
    if (env->ExceptionCheck()) {
        env->ExceptionDescribe();
        env->ExceptionClear();
        return env->NewStringUTF("");
    }
    
    return result;
}

// Call function in WebView
extern "C" JNIEXPORT jstring JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_callFunction(JNIEnv* env, jobject thiz, jstring name, jobjectArray args) {
    std::lock_guard<std::mutex> lock(g_mutex);
    
    if (g_webview_bridge == nullptr || g_webview_bridge_class == nullptr) {
        LOGE("WebView not initialized");
        return env->NewStringUTF("");
    }
    
    jmethodID method = env->GetMethodID(g_webview_bridge_class, "callFunction", "(Ljava/lang/String;[Ljava/lang/String;)Ljava/lang/String;");
    if (method == nullptr) {
        LOGE("Failed to find callFunction method");
        return env->NewStringUTF("");
    }
    
    jstring result = static_cast<jstring>(env->CallObjectMethod(g_webview_bridge, method, name, args));
    if (env->ExceptionCheck()) {
        env->ExceptionDescribe();
        env->ExceptionClear();
        return env->NewStringUTF("");
    }
    
    return result;
}

// Close WebView
extern "C" JNIEXPORT void JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_closeWebView(JNIEnv* env, jobject thiz) {
    std::lock_guard<std::mutex> lock(g_mutex);
    
    if (g_webview_bridge != nullptr) {
        jmethodID method = env->GetMethodID(g_webview_bridge_class, "close", "()V");
        if (method != nullptr) {
            env->CallVoidMethod(g_webview_bridge, method);
        }
        env->DeleteGlobalRef(g_webview_bridge);
        g_webview_bridge = nullptr;
    }
    
    if (g_webview_bridge_class != nullptr) {
        env->DeleteGlobalRef(g_webview_bridge_class);
        g_webview_bridge_class = nullptr;
    }
    
    LOGD("WebView closed");
}

// Go-callable C functions for cgo
extern "C" {

int initWebViewJNI() {
    JNIEnv* env = getJNIEnv();
    if (env == nullptr) {
        return -1;
    }
    
    // We need a Context to create WebView. This would typically be the Application context.
    // For now, we'll return success and let the Java side handle initialization.
    return 0;
}

char* evaluateScriptJNI(const char* script) {
    JNIEnv* env = getJNIEnv();
    if (env == nullptr || g_webview_bridge == nullptr) {
        return strdup("");
    }
    
    jstring jscript = env->NewStringUTF(script);
    jstring result = static_cast<jstring>(env->CallObjectMethod(g_webview_bridge, 
        env->GetMethodID(g_webview_bridge_class, "evaluateScript", "(Ljava/lang/String;)Ljava/lang/String;"), jscript));
    
    env->DeleteLocalRef(jscript);
    
    if (env->ExceptionCheck()) {
        env->ExceptionDescribe();
        env->ExceptionClear();
        return strdup("");
    }
    
    if (result == nullptr) {
        return strdup("");
    }
    
    const char* cstr = env->GetStringUTFChars(result, nullptr);
    char* ret = strdup(cstr);
    env->ReleaseStringUTFChars(result, cstr);
    env->DeleteLocalRef(result);
    
    return ret;
}

char* callFunctionJNI(const char* name, const char** args, int argc) {
    JNIEnv* env = getJNIEnv();
    if (env == nullptr || g_webview_bridge == nullptr) {
        return strdup("");
    }
    
    jstring jname = env->NewStringUTF(name);
    
    // Create String array
    jclass stringClass = env->FindClass("java/lang/String");
    jobjectArray jargs = env->NewObjectArray(argc, stringClass, nullptr);
    
    for (int i = 0; i < argc; i++) {
        jstring jarg = env->NewStringUTF(args[i]);
        env->SetObjectArrayElement(jargs, i, jarg);
        env->DeleteLocalRef(jarg);
    }
    
    jstring result = static_cast<jstring>(env->CallObjectMethod(g_webview_bridge,
        env->GetMethodID(g_webview_bridge_class, "callFunction", "(Ljava/lang/String;[Ljava/lang/String;)Ljava/lang/String;"), jname, jargs));
    
    env->DeleteLocalRef(jname);
    env->DeleteLocalRef(jargs);
    env->DeleteLocalRef(stringClass);
    
    if (env->ExceptionCheck()) {
        env->ExceptionDescribe();
        env->ExceptionClear();
        return strdup("");
    }
    
    if (result == nullptr) {
        return strdup("");
    }
    
    const char* cstr = env->GetStringUTFChars(result, nullptr);
    char* ret = strdup(cstr);
    env->ReleaseStringUTFChars(result, cstr);
    env->DeleteLocalRef(result);
    
    return ret;
}

void closeWebViewJNI() {
    JNIEnv* env = getJNIEnv();
    if (env == nullptr || g_webview_bridge == nullptr) {
        return;
    }
    
    jmethodID method = env->GetMethodID(g_webview_bridge_class, "close", "()V");
    if (method != nullptr) {
        env->CallVoidMethod(g_webview_bridge, method);
    }
    
    env->DeleteGlobalRef(g_webview_bridge);
    g_webview_bridge = nullptr;
    
    if (g_webview_bridge_class != nullptr) {
        env->DeleteGlobalRef(g_webview_bridge_class);
        g_webview_bridge_class = nullptr;
    }
}

// C-callable function for Go cgo - initialize WebView (called from Go after Java side init)
extern "C" int initWebViewJNI() {
    // This is called from Go, but the actual WebView initialization happens on Java side
    // via UnifiedNativeBridge.initWebView(Context)
    // Return success - Java side handles the actual initialization
    return 0;
}

// C-callable functions for Go cgo
extern "C" {

char* evaluateScriptJNI(const char* script) {
    JNIEnv* env = getJNIEnv();
    if (env == nullptr || g_webview_bridge == nullptr) {
        return strdup("");
    }
    
    jstring jscript = env->NewStringUTF(script);
    jstring result = static_cast<jstring>(env->CallObjectMethod(g_webview_bridge, 
        env->GetMethodID(g_webview_bridge_class, "evaluateScript", "(Ljava/lang/String;)Ljava/lang/String;"), jscript));
    
    env->DeleteLocalRef(jscript);
    
    if (env->ExceptionCheck()) {
        env->ExceptionDescribe();
        env->ExceptionClear();
        return strdup("");
    }
    
    if (result == nullptr) {
        return strdup("");
    }
    
    const char* cstr = env->GetStringUTFChars(result, nullptr);
    char* ret = strdup(cstr);
    env->ReleaseStringUTFChars(result, cstr);
    env->DeleteLocalRef(result);
    
    return ret;
}

char* callFunctionJNI(const char* name, const char** args, int argc) {
    JNIEnv* env = getJNIEnv();
    if (env == nullptr || g_webview_bridge == nullptr) {
        return strdup("");
    }
    
    jstring jname = env->NewStringUTF(name);
    
    // Create String array
    jclass stringClass = env->FindClass("java/lang/String");
    jobjectArray jargs = env->NewObjectArray(argc, stringClass, nullptr);
    
    for (int i = 0; i < argc; i++) {
        jstring jarg = env->NewStringUTF(args[i]);
        env->SetObjectArrayElement(jargs, i, jarg);
        env->DeleteLocalRef(jarg);
    }
    
    jstring result = static_cast<jstring>(env->CallObjectMethod(g_webview_bridge,
        env->GetMethodID(g_webview_bridge_class, "callFunction", "(Ljava/lang/String;[Ljava/lang/String;)Ljava/lang/String;"), jname, jargs));
    
    env->DeleteLocalRef(jname);
    env->DeleteLocalRef(jargs);
    env->DeleteLocalRef(stringClass);
    
    if (env->ExceptionCheck()) {
        env->ExceptionDescribe();
        env->ExceptionClear();
        return strdup("");
    }
    
    if (result == nullptr) {
        return strdup("");
    }
    
    const char* cstr = env->GetStringUTFChars(result, nullptr);
    char* ret = strdup(cstr);
    env->ReleaseStringUTFChars(result, cstr);
    env->DeleteLocalRef(result);
    
    return ret;
}

void closeWebViewJNI() {
    JNIEnv* env = getJNIEnv();
    if (env == nullptr || g_webview_bridge == nullptr) {
        return;
    }
    
    jmethodID method = env->GetMethodID(g_webview_bridge_class, "close", "()V");
    if (method != nullptr) {
        env->CallVoidMethod(g_webview_bridge, method);
    }
    
    env->DeleteGlobalRef(g_webview_bridge);
    g_webview_bridge = nullptr;
    
    if (g_webview_bridge_class != nullptr) {
        env->DeleteGlobalRef(g_webview_bridge_class);
        g_webview_bridge_class = nullptr;
    }
}

} // extern "C"