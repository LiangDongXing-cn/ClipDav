package com.clipdav.app.clipboard;

interface IClipboardBridge {
    void destroy() = 16777114;
    String getPrimaryClipText() = 1;
    boolean setPrimaryClipText(String text) = 2;
}
