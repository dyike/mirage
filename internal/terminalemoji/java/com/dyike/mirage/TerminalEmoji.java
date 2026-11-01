package com.dyike.mirage;

import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Rect;
import java.io.ByteArrayOutputStream;

public final class TerminalEmoji {
    public static byte[] render(String text, int size, int width, int height) {
        if (width <= 0 || height <= 0 || width > 512 || height > 512) return null;
        Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG | Paint.SUBPIXEL_TEXT_FLAG);
        paint.setTextSize(size);
        paint.setColor(0xffffffff);
        Rect bounds = new Rect();
        paint.getTextBounds(text, 0, text.length(), bounds);
        float scale = Math.min(1f, Math.min((float) width / Math.max(1, bounds.width()),
                                          (float) height / Math.max(1, bounds.height())));
        paint.setTextSize(size * scale);
        paint.getTextBounds(text, 0, text.length(), bounds);
        Bitmap bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888);
        try {
            Canvas canvas = new Canvas(bitmap);
            canvas.drawText(text, (width - bounds.width()) / 2f - bounds.left,
                            (height - bounds.height()) / 2f - bounds.top, paint);
            ByteArrayOutputStream stream = new ByteArrayOutputStream();
            bitmap.compress(Bitmap.CompressFormat.PNG, 100, stream);
            return stream.toByteArray();
        } finally {
            bitmap.recycle();
        }
    }
}
