cmake_minimum_required(VERSION 3.18.1)
project("webview_bridge" LANGUAGES CXX)

# Set C++ standard
set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

# Android log library
find_library(log_lib log)
find_library(android_lib android)

# Create shared library
add_library(
    webview_bridge
    SHARED
    webview_bridge.cpp
)

# Link libraries
target_link_libraries(
    webview_bridge
    ${log_lib}
    ${android_lib}
)

# Include directories
target_include_directories(
    webview_bridge
    PRIVATE
    ${CMAKE_CURRENT_SOURCE_DIR}
)