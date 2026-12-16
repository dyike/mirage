package com.dyike.mirage;

import android.app.Activity;
import android.content.Context;
import android.graphics.Color;
import android.graphics.Typeface;
import android.os.Handler;
import android.os.Looper;
import android.text.*;
import android.view.*;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputMethodManager;
import android.widget.*;
import java.nio.charset.StandardCharsets;
import java.util.*;
import org.json.*;

public final class NativeFields {
    private static final Handler mainHandler = new Handler(Looper.getMainLooper());
    private static final Map<Integer, Field> fields = new HashMap<>();
    private static native void focus(int token, boolean active);
    private static native void edit(int token, byte[] utf8, boolean submit);

    static void destroyed(Activity activity) {
        Iterator<Field> entries = fields.values().iterator();
        while (entries.hasNext()) {
            if (entries.next().getContext() == activity)
                entries.remove();
        }
    }

    public static void update(byte[] data) {
        Activity activity = ClipboardProvider.foregroundActivity;
        if (activity == null)
            return;
        // A Gio frame can arrive during window inset dispatch. Defer child mutations
        // until Android finishes walking the view hierarchy.
        mainHandler.post(new Runnable() {
            @Override
            public void run() {
                if (activity != ClipboardProvider.foregroundActivity)
                    return;
                try {
                    String payload = new String(data, StandardCharsets.UTF_8);
                    if ("input-method-picker".equals(payload)) {
                        ((InputMethodManager) activity.getSystemService(Context.INPUT_METHOD_SERVICE)).showInputMethodPicker();
                        return;
                    }
                    FrameLayout content = activity.findViewById(android.R.id.content);
                    FrameLayout layer = (FrameLayout) content.getChildAt(0);
                    if ("dismiss".equals(payload)) {
                        for (Field field : fields.values()) {
                            if (field.hasFocus()) field.dismiss();
                        }
                        ((InputMethodManager) activity.getSystemService(Context.INPUT_METHOD_SERVICE))
                            .hideSoftInputFromWindow(layer.getWindowToken(), 0);
                        return;
                    }
                    // Observe touches delivered to Gio without consuming them. Native
                    // fields receive their own touches and can switch focus normally.
                    layer.getChildAt(0).setOnTouchListener(new View.OnTouchListener() {
                        public boolean onTouch(View target, MotionEvent event) {
                            if (event.getActionMasked() == MotionEvent.ACTION_DOWN) {
                                for (Field field : fields.values()) {
                                    if (field.hasFocus()) field.dismiss();
                                }
                            }
                            return false;
                        }
                    });
                    JSONArray list = new JSONArray(new String(data, StandardCharsets.UTF_8));
                    Set<Integer> keep = new HashSet<>();
                    for (int i = 0; i < list.length(); i++) {
                        JSONObject item = list.getJSONObject(i);
                        int token = item.getInt("Token");
                        keep.add(token);
                        Field field = fields.get(token);
                        if (field == null || field.getParent() != layer) {
                            field = new Field(activity, item);
                            fields.put(token, field);
                            layer.addView(field);
                        }
                        field.apply(item);
                    }
                    Iterator<Map.Entry<Integer, Field>> it = fields.entrySet().iterator();
                    while (it.hasNext()) {
                        Map.Entry<Integer, Field> entry = it.next();
                        if (keep.contains(entry.getKey()))
                            continue;
                        Field f = entry.getValue();
                        if (f.hasFocus()) {
                            ((InputMethodManager) activity.getSystemService(
                                 Context.INPUT_METHOD_SERVICE))
                                .hideSoftInputFromWindow(f.getWindowToken(), 0);
                            layer.getChildAt(0).requestFocus();
                        }
                        if (f.getParent() != null)
                            ((ViewGroup) f.getParent()).removeView(f);
                        it.remove();
                    }
                } catch (JSONException e) {
                    throw new IllegalArgumentException(e);
                }
            }
        });
    }

    private static final class Field extends EditText {
        final int token;
        int ink, background;
        final boolean multiline;
        boolean syncing, focusRequest, forwarding;
        float downX, downY;
        static int parseBackground(JSONObject spec, boolean dark) {
            if (spec.optBoolean("Transparent", false)) {
                return Color.TRANSPARENT;
            }
            JSONObject bg = spec.optJSONObject("Background");
            if (bg != null && bg.optInt("A", 0) > 0) {
                return Color.argb(bg.optInt("A"), bg.optInt("R"), bg.optInt("G"), bg.optInt("B"));
            }
            return dark ? Color.rgb(28, 30, 36) : Color.WHITE;
        }
        Field(Activity a, JSONObject spec) throws JSONException {
            super(a);
            token = spec.getInt("Token");
            multiline = spec.getBoolean("Multiline");
            boolean dark = spec.getBoolean("Dark"), password = spec.getBoolean("Password");
            ink = dark ? Color.WHITE : Color.rgb(29, 29, 31);
            background = parseBackground(spec, dark);
            setSingleLine(!multiline);
            setInputType(InputType.TYPE_CLASS_TEXT
                | (password         ? InputType.TYPE_TEXT_VARIATION_PASSWORD
                        : multiline ? InputType.TYPE_TEXT_FLAG_MULTI_LINE
                                    : InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS));
            setImeOptions(EditorInfo.IME_FLAG_NO_EXTRACT_UI
                | (multiline ? EditorInfo.IME_ACTION_NONE : EditorInfo.IME_ACTION_DONE));
            if (spec.getBoolean("Mono"))
                setTypeface(Typeface.MONOSPACE);
            setTextSize(spec.getInt("Size"));
            int pad = Math.round(spec.getInt("Padding") * getResources().getDisplayMetrics().density);
            setPadding(pad, multiline ? pad : 0, pad, multiline ? pad : 0);
            setGravity(Gravity.START | (multiline ? Gravity.TOP : Gravity.CENTER_VERTICAL));
            setContentDescription(spec.getString("Label"));
            setHint(spec.getString("Hint"));
            setText(spec.getString("Text"));
            style(false);
            setOnFocusChangeListener(new View.OnFocusChangeListener() {
                public void onFocusChange(View v, boolean focused) {
                    style(focused);
                    focus(token, focused);
                }
            });
            addTextChangedListener(new TextWatcher() {
                public void beforeTextChanged(CharSequence s, int st, int n, int after) {}
                public void onTextChanged(CharSequence s, int st, int before, int n) {
                    if (!syncing)
                        send(false);
                }
                public void afterTextChanged(Editable e) {}
            });
            setOnEditorActionListener(new TextView.OnEditorActionListener() {
                public boolean onEditorAction(TextView v, int id, KeyEvent e) {
                    if (id == EditorInfo.IME_ACTION_DONE) {
                        send(true);
                        dismiss();
                        return true;
                    }
                    return false;
                }
            });
        }
        void dismiss() {
            ((InputMethodManager) getContext().getSystemService(Context.INPUT_METHOD_SERVICE))
                .hideSoftInputFromWindow(getWindowToken(), 0);
            clearFocus();
            if (getParent() instanceof ViewGroup)
                ((ViewGroup) getParent()).getChildAt(0).requestFocus();
        }
        void style(boolean active) {
            setBackgroundColor(active ? background : Color.TRANSPARENT);
            setTextColor(active ? ink : Color.TRANSPARENT);
            setHintTextColor(active ? Color.GRAY : Color.TRANSPARENT);
        }
        void send(boolean submit) {
            edit(token, getText().toString().getBytes(StandardCharsets.UTF_8), submit);
        }
        void apply(JSONObject item) throws JSONException {
            boolean dark = item.getBoolean("Dark");
            int nextInk = dark ? Color.WHITE : Color.rgb(29, 29, 31);
            int nextBg = parseBackground(item, dark);
            if (nextInk != ink || nextBg != background) {
                ink = nextInk;
                background = nextBg;
                style(hasFocus());
            }
            FrameLayout.LayoutParams p = (FrameLayout.LayoutParams) getLayoutParams();
            int x = item.getInt("X"), y = item.getInt("Y"), w = item.getInt("W"), h = item.getInt("H");
            if (p.leftMargin != x || p.topMargin != y || p.width != w || p.height != h) {
                p.gravity = Gravity.TOP | Gravity.LEFT;
                p.leftMargin = x;
                p.topMargin = y;
                p.width = w;
                p.height = h;
                setLayoutParams(p);
            }
            String text = item.getString("Text");
            if (!hasFocus() && !getText().toString().equals(text)) {
                syncing = true;
                setText(text);
                syncing = false;
            }
            boolean focus = item.getBoolean("Focus");
            if (focus && !focusRequest && !hasFocus()) {
                requestFocus();
                ((InputMethodManager) getContext().getSystemService(Context.INPUT_METHOD_SERVICE))
                    .showSoftInput(this, InputMethodManager.SHOW_IMPLICIT);
            }
            focusRequest = focus;
        }
        // Let a vertical swipe scroll the surrounding Gio form. Once text
        // is selected, the platform owns all selection and handle gestures.
        @Override
        public boolean onTouchEvent(MotionEvent e) {
            int action = e.getActionMasked();
            if (action == MotionEvent.ACTION_DOWN) {
                downX = e.getX();
                downY = e.getY();
                forwarding = false;
            }
            if (action == MotionEvent.ACTION_MOVE && !forwarding && !multiline && !hasSelection()
                && e.getEventTime() - e.getDownTime() < ViewConfiguration.getLongPressTimeout()) {
                float dx = Math.abs(e.getX() - downX), dy = Math.abs(e.getY() - downY);
                if (dy > ViewConfiguration.get(getContext()).getScaledTouchSlop() && dy > dx) {
                    MotionEvent cancel = MotionEvent.obtain(e);
                    cancel.setAction(MotionEvent.ACTION_CANCEL);
                    super.onTouchEvent(cancel);
                    cancel.recycle();
                    forwarding = true;
                    MotionEvent down = MotionEvent.obtain(
                        e.getDownTime(), e.getDownTime(), MotionEvent.ACTION_DOWN, downX, downY, 0);
                    forward(down);
                    down.recycle();
                }
            }
            if (forwarding) {
                forward(e);
                return true;
            }
            return super.onTouchEvent(e);
        }
        void forward(MotionEvent e) {
            View target = ((ViewGroup) getParent()).getChildAt(0);
            MotionEvent copy = MotionEvent.obtain(e);
            copy.offsetLocation(getLeft() - target.getLeft(), getTop() - target.getTop());
            target.dispatchTouchEvent(copy);
            copy.recycle();
        }
    }
}
