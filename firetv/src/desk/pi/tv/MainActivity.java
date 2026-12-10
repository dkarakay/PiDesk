package desk.pi.tv;

import android.app.Activity;
import android.os.Bundle;
import android.os.Handler;
import android.view.KeyEvent;
import android.view.View;
import android.view.WindowManager;
import android.webkit.ValueCallback;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;

/** PiDesk on the TV: the Pi's page, full screen; the remote's arrows switch screens. */
public class MainActivity extends Activity {
    private WebView web;
    private String url;
    private final Handler handler = new Handler();

    @Override
    protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        url = getString(R.string.pidesk_url);
        web = new WebView(this);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setMediaPlaybackRequiresUserGesture(false);
        web.setBackgroundColor(0xFF17171C);
        web.setWebViewClient(new WebViewClient() {
            @Override
            public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
                return false; // stay inside the app
            }

            @Override
            public void onReceivedError(WebView v, WebResourceRequest r, WebResourceError e) {
                if (!r.isForMainFrame()) return;
                v.loadData("<body style='background:#17171c;color:#ccc;font:28px sans-serif;"
                        + "display:grid;place-items:center;height:90vh;margin:0'>"
                        + "<div>PiDesk is not reachable at " + url.replace("?remote=1", "")
                        + "<br><small>Trying again…</small></div></body>", "text/html", "utf-8");
                handler.postDelayed(new Runnable() {
                    @Override
                    public void run() {
                        web.loadUrl(url);
                    }
                }, 10000);
            }
        });
        setContentView(web);
        hideBars();
        web.requestFocus();
        web.loadUrl(url);
    }

    private void hideBars() {
        web.setSystemUiVisibility(View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                | View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY | View.SYSTEM_UI_FLAG_LAYOUT_STABLE);
    }

    @Override
    public void onWindowFocusChanged(boolean focus) {
        super.onWindowFocusChanged(focus);
        if (focus) hideBars();
    }

    @Override
    public boolean onKeyDown(int code, KeyEvent e) {
        if (code == KeyEvent.KEYCODE_MENU) { // ☰ on the remote: PiDesk's ⋯ menu
            web.evaluateJavascript("window.pideskMenu && window.pideskMenu()", null);
            return true;
        }
        return super.onKeyDown(code, e);
    }

    /** Back closes PiDesk's menu / highlight first; leaves the app only when nothing is open. */
    @Override
    public void onBackPressed() {
        web.evaluateJavascript("(window.pideskBack && window.pideskBack()) ? 1 : 0", new ValueCallback<String>() {
            @Override
            public void onReceiveValue(String handled) {
                if (!"1".equals(handled)) finish();
            }
        });
    }

    @Override
    protected void onResume() {
        super.onResume();
        web.onResume();
    }

    @Override
    protected void onPause() {
        web.onPause();
        super.onPause();
    }
}
