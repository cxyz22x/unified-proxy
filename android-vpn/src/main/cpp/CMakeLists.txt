cmake_minimum_required(VERSION 3.22.1)
project("unified_proxy_jni" LANGUAGES C CXX)

# Include the unified proxy native library
add_library(unified_proxy SHARED IMPORTED)
set_target_properties(unified_proxy PROPERTIES
    IMPORTED_LOCATION ${CMAKE_SOURCE_DIR}/../../../jniLibs/${ANDROID_ABI}/libunified_proxy.so
)

# JNI wrapper library for Android-specific functionality
add_library(unified_proxy_jni SHARED
    unified_proxy_jni.cpp
)

target_link_libraries(unified_proxy_jni
    unified_proxy
    log
    android
)

target_include_directories(unified_proxy_jni PRIVATE
    ${CMAKE_SOURCE_DIR}/../../../../internal/jni
    ${CMAKE_SOURCE_DIR}/../../../../internal/backend/v2tun
)

target_compile_options(unified_proxy_jni PRIVATE
    -std=c++17
    -frtti
    -fexceptions
    -Wall
    -Wextra
)