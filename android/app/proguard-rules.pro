-keep class com.clipdav.app.clipboard.ShizukuClipboardUserService {
    public <init>();
    *;
}
-keep interface com.clipdav.app.clipboard.IClipboardBridge { *; }
-keep class com.clipdav.app.clipboard.IClipboardBridge$* { *; }
-dontwarn android.os.ServiceManager
-dontwarn android.content.IClipboard$Stub
