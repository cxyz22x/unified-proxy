#include <jni.h>
#include <android/log.h>
#include <string.h>
#include <stdlib.h>

#define LOG_TAG "UnifiedProxyWebView"
#define LOGD(...) __android_log_print(ANDROID_LOG_DEBUG, LOG_TAG, __VA_ARGS__)
#define LOGE(...) __android_log_print(ANDROID_LOG_ERROR, LOG_TAG, __VA_ARGS__)

static JavaVM* g_jvm = NULL;
static jobject g_webview_bridge = NULL;
static jclass g_webview_bridge_class = NULL;

// JNI_OnLoad to cache JavaVM
JNIEXPORT jint JNICALL JNI_OnLoad(JavaVM* vm, void* reserved) {
    g_jvm = vm;
    JNIEnv* env;
    if ((*vm)->GetEnv(vm, (void**)&env, JNI_VERSION_1_6) != JNI_OK) {
        return JNI_ERR;
    }
    
    // Find the WebViewBridge class
    jclass cls = (*env)->FindClass(env, "com/unifiedproxy/vpn/WebViewBridge");
    if (cls == NULL) {
        LOGE("Failed to find WebViewBridge class");
        return JNI_ERR;
    }
    
    g_webview_bridge_class = (jclass)(*env)->NewGlobalRef(env, cls);
    (*env)->DeleteLocalRef(env, cls);
    
    LOGD("JNI_OnLoad successful");
    return JNI_VERSION_1_6;
}

// JNI_OnUnload to clean up
JNIEXPORT void JNICALL JNI_OnUnload(JavaVM* vm, void* reserved) {
    JNIEnv* env;
    if ((*vm)->GetEnv(vm, (void**)&env, JNI_VERSION_1_6) != JNI_OK) {
        return;
    }
    
    if (g_webview_bridge != NULL) {
        (*env)->DeleteGlobalRef(env, g_webview_bridge);
        g_webview_bridge = NULL;
    }
    
    if (g_webview_bridge_class != NULL) {
        (*env)->DeleteGlobalRef(env, g_webview_bridge_class);
        g_webview_bridge_class = NULL;
    }
    
    g_jvm = NULL;
}

// Helper to get JNIEnv
static JNIEnv* getJNIEnv() {
    JNIEnv* env;
    if ((*g_jvm)->GetEnv(g_jvm, (void**)&env, JNI_VERSION_1_6) != JNI_OK) {
        if ((*g_jvm)->AttachCurrentThread(g_jvm, &env, NULL) != JNI_OK) {
            return NULL;
        }
    }
    return env;
}

// Initialize WebView - called from Go
int initWebViewJNI() {
    // This is called from Go, but the actual WebView initialization happens on Java side
    // via UnifiedNativeBridge.initWebView(Context)
    // Return success - Java side handles the actual initialization
    LOGD("initWebViewJNI called from Go");
    return 0;
}

// Load hsw bundle into WebView - called from Go
int loadHswBundleJNI(const char* bundleSource) {
    JNIEnv* env = getJNIEnv();
    if (env == NULL || g_webview_bridge == NULL) {
        LOGE("WebView not initialized in loadHswBundleJNI");
        return -1;
    }
    
    jstring jscript = (*env)->NewStringUTF(env, bundleSource);
    jmethodID method = (*env)->GetMethodID(env, g_webview_bridge_class, "loadHswBundle", "(Ljava/lang/String;)Z");
    if (method == NULL) {
        LOGE("Failed to find loadHswBundle method");
        (*env)->DeleteLocalRef(env, jscript);
        return -1;
    }
    
    jboolean result = (*env)->CallBooleanMethod(env, g_webview_bridge, method, jscript);
    (*env)->DeleteLocalRef(env, jscript);
    
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionDescribe(env);
        (*env)->ExceptionClear(env);
        return -1;
    }
    
    return result == JNI_TRUE ? 0 : -1;
}

// Evaluate script in WebView - called from Go
char* evaluateScriptJNI(const char* script) {
    JNIEnv* env = getJNIEnv();
    if (env == NULL || g_webview_bridge == NULL) {
        LOGE("WebView not initialized in evaluateScriptJNI");
        return strdup("");
    }
    
    jstring jscript = (*env)->NewStringUTF(env, script);
    jmethodID method = (*env)->GetMethodID(env, g_webview_bridge_class, "evaluateScript", "(Ljava/lang/String;)Ljava/lang/String;");
    if (method == NULL) {
        LOGE("Failed to find evaluateScript method");
        (*env)->DeleteLocalRef(env, jscript);
        return strdup("");
    }
    
    jstring result = (jstring)(*env)->CallObjectMethod(env, g_webview_bridge, method, jscript);
    (*env)->DeleteLocalRef(env, jscript);
    
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionDescribe(env);
        (*env)->ExceptionClear(env);
        return strdup("");
    }
    
    if (result == NULL) {
        return strdup("");
    }
    
    const char* cstr = (*env)->GetStringUTFChars(env, result, NULL);
    char* ret = strdup(cstr);
    (*env)->ReleaseStringUTFChars(env, result, cstr);
    (*env)->DeleteLocalRef(env, result);
    
    return ret;
}

// Call function in WebView - called from Go
char* callFunctionJNI(const char* name, const char** args, int argc) {
    JNIEnv* env = getJNIEnv();
    if (env == NULL || g_webview_bridge == NULL) {
        LOGE("WebView not initialized in callFunctionJNI");
        return strdup("");
    }
    
    jstring jname = (*env)->NewStringUTF(env, name);
    
    // Create String array
    jclass stringClass = (*env)->FindClass(env, "java/lang/String");
    jobjectArray jargs = (*env)->NewObjectArray(env, argc, stringClass, NULL);
    
    for (int i = 0; i < argc; i++) {
        jstring jarg = (*env)->NewStringUTF(env, args[i]);
        (*env)->SetObjectArrayElement(env, jargs, i, jarg);
        (*env)->DeleteLocalRef(env, jarg);
    }
    
    jmethodID method = (*env)->GetMethodID(env, g_webview_bridge_class, "callFunction", "(Ljava/lang/String;[Ljava/lang/String;)Ljava/lang/String;");
    if (method == NULL) {
        LOGE("Failed to find callFunction method");
        (*env)->DeleteLocalRef(env, jname);
        (*env)->DeleteLocalRef(env, jargs);
        (*env)->DeleteLocalRef(env, stringClass);
        return strdup("");
    }
    
    jstring result = (jstring)(*env)->CallObjectMethod(env, g_webview_bridge, method, jname, jargs);
    
    (*env)->DeleteLocalRef(env, jname);
    (*env)->DeleteLocalRef(env, jargs);
    (*env)->DeleteLocalRef(env, stringClass);
    
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionDescribe(env);
        (*env)->ExceptionClear(env);
        return strdup("");
    }
    
    if (result == NULL) {
        return strdup("");
    }
    
    const char* cstr = (*env)->GetStringUTFChars(env, result, NULL);
    char* ret = strdup(cstr);
    (*env)->ReleaseStringUTFChars(env, result, cstr);
    (*env)->DeleteLocalRef(env, result);
    
    return ret;
}

// Close WebView - called from Go
void closeWebViewJNI() {
    JNIEnv* env = getJNIEnv();
    if (env == NULL || g_webview_bridge == NULL) {
        return;
    }
    
    jmethodID method = (*env)->GetMethodID(env, g_webview_bridge_class, "close", "()V");
    if (method != NULL) {
        (*env)->CallVoidMethod(env, g_webview_bridge, method);
    }
    
    (*env)->DeleteGlobalRef(env, g_webview_bridge);
    g_webview_bridge = NULL;
    
    if (g_webview_bridge_class != NULL) {
        (*env)->DeleteGlobalRef(env, g_webview_bridge_class);
        g_webview_bridge_class = NULL;
    }
    
    LOGD("WebView closed");
}

// Initialize WebView from Java side (called by UnifiedNativeBridge)
JNIEXPORT jboolean JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_initWebView(JNIEnv* env, jobject thiz, jobject context) {
    if (g_webview_bridge != NULL) {
        LOGD("WebView already initialized");
        return JNI_TRUE;
    }
    
    jclass bridge_class = (*env)->FindClass(env, "com/unifiedproxy/vpn/WebViewBridge");
    if (bridge_class == NULL) {
        LOGE("Failed to find WebViewBridge class");
        return JNI_FALSE;
    }
    
    jmethodID constructor = (*env)->GetMethodID(env, bridge_class, "<init>", "(Landroid/content/Context;)V");
    if (constructor == NULL) {
        LOGE("Failed to find WebViewBridge constructor");
        (*env)->DeleteLocalRef(env, bridge_class);
        return JNI_FALSE;
    }
    
    jobject bridge = (*env)->NewObject(env, bridge_class, constructor, context);
    if (bridge == NULL) {
        LOGE("Failed to create WebViewBridge instance");
        (*env)->DeleteLocalRef(env, bridge_class);
        return JNI_FALSE;
    }
    
    g_webview_bridge = (*env)->NewGlobalRef(env, bridge);
    // g_webview_bridge_class already set in JNI_OnLoad
    
    // Load JavaScript assets
    jmethodID loadAssetsMethod = (*env)->GetMethodID(env, bridge_class, "loadAssets", "()Z");
    if (loadAssetsMethod != NULL) {
        jboolean result = (*env)->CallBooleanMethod(env, g_webview_bridge, loadAssetsMethod);
        if ((*env)->ExceptionCheck(env)) {
            (*env)->ExceptionDescribe(env);
            (*env)->ExceptionClear(env);
            LOGE("Failed to load JavaScript assets");
        } else if (result == JNI_TRUE) {
            LOGD("JavaScript assets loaded successfully");
        }
    }
    
    (*env)->DeleteLocalRef(env, bridge);
    (*env)->DeleteLocalRef(env, bridge_class);
    
    LOGD("WebView initialized successfully from Java");
    return JNI_TRUE;
}

// Evaluate script from Java side
JNIEXPORT jstring JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_evaluateScript(JNIEnv* env, jobject thiz, jstring script) {
    if (g_webview_bridge == NULL || g_webview_bridge_class == NULL) {
        LOGE("WebView not initialized");
        return (*env)->NewStringUTF(env, "");
    }
    
    jmethodID method = (*env)->GetMethodID(env, g_webview_bridge_class, "evaluateScript", "(Ljava/lang/String;)Ljava/lang/String;");
    if (method == NULL) {
        LOGE("Failed to find evaluateScript method");
        return (*env)->NewStringUTF(env, "");
    }
    
    jstring result = (jstring)(*env)->CallObjectMethod(env, g_webview_bridge, method, script);
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionDescribe(env);
        (*env)->ExceptionClear(env);
        return (*env)->NewStringUTF(env, "");
    }
    
    return result;
}

// Call function from Java side
JNIEXPORT jstring JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_callFunction(JNIEnv* env, jobject thiz, jstring name, jobjectArray args) {
    if (g_webview_bridge == NULL || g_webview_bridge_class == NULL) {
        LOGE("WebView not initialized");
        return (*env)->NewStringUTF(env, "");
    }
    
    jmethodID method = (*env)->GetMethodID(env, g_webview_bridge_class, "callFunction", "(Ljava/lang/String;[Ljava/lang/String;)Ljava/lang/String;");
    if (method == NULL) {
        LOGE("Failed to find callFunction method");
        return (*env)->NewStringUTF(env, "");
    }
    
    jstring result = (jstring)(*env)->CallObjectMethod(env, g_webview_bridge, method, name, args);
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionDescribe(env);
        (*env)->ExceptionClear(env);
        return (*env)->NewStringUTF(env, "");
    }
    
    return result;
}

// Close WebView from Java side
JNIEXPORT void JNICALL
Java_com_unifiedproxy_vpn_UnifiedNativeBridge_closeWebView(JNIEnv* env, jobject thiz) {
    if (g_webview_bridge != NULL) {
        jmethodID method = (*env)->GetMethodID(env, g_webview_bridge_class, "close", "()V");
        if (method != NULL) {
            (*env)->CallVoidMethod(env, g_webview_bridge, method);
        }
        (*env)->DeleteGlobalRef(env, g_webview_bridge);
        g_webview_bridge = NULL;
    }
    
    if (g_webview_bridge_class != NULL) {
        (*env)->DeleteGlobalRef(env, g_webview_bridge_class);
        g_webview_bridge_class = NULL;
    }
    
    LOGD("WebView closed from Java");
}