package com.legeclo.offline;

import android.content.Context;
import android.content.res.ColorStateList;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.RippleDrawable;
import android.os.Build;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.Switch;
import android.widget.TextView;

public final class M3Ui {
    public final int surface;
    public final int surfaceContainer;
    public final int surfaceContainerHigh;
    public final int primary;
    public final int onPrimary;
    public final int primaryContainer;
    public final int onPrimaryContainer;
    public final int onSurface;
    public final int onSurfaceVariant;
    public final int outlineVariant;
    public final int error;

    private final float density;

    public M3Ui(Context ctx) {
        this.density = ctx.getResources().getDisplayMetrics().density;
        if (Build.VERSION.SDK_INT >= 31) {
            this.surface = getSysColor(ctx, android.R.color.system_neutral1_10, 0xFFF7F8FA);
            this.surfaceContainer = getSysColor(ctx, android.R.color.system_neutral1_50, 0xFFECEFF4);
            this.surfaceContainerHigh = getSysColor(ctx, android.R.color.system_neutral1_100, 0xFFE2E7EF);
            this.primary = getSysColor(ctx, android.R.color.system_accent1_600, 0xFF2F5E7E);
            this.onPrimary = Color.WHITE;
            this.primaryContainer = getSysColor(ctx, android.R.color.system_accent1_100, 0xFFD6E7F5);
            this.onPrimaryContainer = getSysColor(ctx, android.R.color.system_accent1_900, 0xFF0E293D);
            this.onSurface = getSysColor(ctx, android.R.color.system_neutral1_900, 0xFF1B1E23);
            this.onSurfaceVariant = getSysColor(ctx, android.R.color.system_neutral2_700, 0xFF5A6270);
            this.outlineVariant = getSysColor(ctx, android.R.color.system_neutral2_200, 0xFFD4DAE3);
        } else {
            this.surface = 0xFFF7F8FA;
            this.surfaceContainer = 0xFFECEFF4;
            this.surfaceContainerHigh = 0xFFE2E7EF;
            this.primary = 0xFF2F5E7E;
            this.onPrimary = Color.WHITE;
            this.primaryContainer = 0xFFD6E7F5;
            this.onPrimaryContainer = 0xFF0E293D;
            this.onSurface = 0xFF1B1E23;
            this.onSurfaceVariant = 0xFF5A6270;
            this.outlineVariant = 0xFFD4DAE3;
        }
        this.error = 0xFFB3261E;
    }

    private static int getSysColor(Context ctx, int resId, int fallback) {
        try {
            return ctx.getColor(resId);
        } catch (Throwable t) {
            return fallback;
        }
    }

    public int dp(int v) {
        return Math.round(v * density);
    }

    public GradientDrawable roundedBg(int color, int radiusDp) {
        GradientDrawable d = new GradientDrawable();
        d.setColor(color);
        d.setCornerRadius(dp(radiusDp));
        return d;
    }

    public GradientDrawable outlinedBg(int color, int strokeColor, int radiusDp) {
        GradientDrawable d = roundedBg(color, radiusDp);
        d.setStroke(Math.max(1, dp(1)), strokeColor);
        return d;
    }

    public RippleDrawable rippleRounded(int color, int rippleColor, int radiusDp) {
        return new RippleDrawable(ColorStateList.valueOf(rippleColor), roundedBg(color, radiusDp), null);
    }

    public LinearLayout card(Context ctx) {
        LinearLayout ll = new LinearLayout(ctx);
        ll.setOrientation(LinearLayout.VERTICAL);
        ll.setBackground(roundedBg(surfaceContainer, 20));
        int p = dp(16);
        ll.setPadding(p, p, p, p);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        lp.bottomMargin = dp(12);
        ll.setLayoutParams(lp);
        return ll;
    }

    public TextView sectionTitle(Context ctx, String text) {
        TextView tv = new TextView(ctx);
        tv.setText(text);
        tv.setTextColor(onSurfaceVariant);
        tv.setTextSize(TypedValue.COMPLEX_UNIT_SP, 12);
        tv.setTypeface(Typeface.DEFAULT_BOLD);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        lp.bottomMargin = dp(8);
        tv.setLayoutParams(lp);
        return tv;
    }

    public Button filledButton(Context ctx, String label) {
        Button b = new Button(ctx);
        b.setText(label);
        b.setAllCaps(false);
        b.setTextColor(onPrimary);
        b.setTextSize(TypedValue.COMPLEX_UNIT_SP, 15);
        b.setTypeface(Typeface.DEFAULT_BOLD);
        b.setBackground(rippleRounded(primary, 0x33FFFFFF, 24));
        b.setStateListAnimator(null);
        b.setPadding(dp(20), dp(12), dp(20), dp(12));
        b.setMinimumHeight(dp(48));
        return b;
    }

    public Button tonalButton(Context ctx, String label) {
        Button b = new Button(ctx);
        b.setText(label);
        b.setAllCaps(false);
        b.setTextColor(onPrimaryContainer);
        b.setTextSize(TypedValue.COMPLEX_UNIT_SP, 14);
        b.setTypeface(Typeface.DEFAULT_BOLD);
        b.setBackground(rippleRounded(primaryContainer, 0x22000000, 20));
        b.setStateListAnimator(null);
        b.setPadding(dp(16), dp(10), dp(16), dp(10));
        b.setMinimumHeight(dp(44));
        return b;
    }

    public Button outlinedButton(Context ctx, String label, int textColor) {
        Button b = new Button(ctx);
        b.setText(label);
        b.setAllCaps(false);
        b.setTextColor(textColor);
        b.setTextSize(TypedValue.COMPLEX_UNIT_SP, 14);
        b.setBackground(new RippleDrawable(
                ColorStateList.valueOf(0x1A000000),
                outlinedBg(Color.TRANSPARENT, outlineVariant, 20),
                null));
        b.setStateListAnimator(null);
        b.setPadding(dp(16), dp(10), dp(16), dp(10));
        b.setMinimumHeight(dp(44));
        return b;
    }

    public TextView chip(Context ctx, String label, boolean selected) {
        TextView tv = new TextView(ctx);
        tv.setText(label);
        tv.setGravity(Gravity.CENTER);
        tv.setTextSize(TypedValue.COMPLEX_UNIT_SP, 13);
        tv.setTypeface(selected ? Typeface.DEFAULT_BOLD : Typeface.DEFAULT);
        tv.setTextColor(selected ? onPrimaryContainer : onSurfaceVariant);
        tv.setBackground(selected
                ? roundedBg(primaryContainer, 16)
                : outlinedBg(Color.TRANSPARENT, outlineVariant, 16));
        tv.setPadding(dp(14), dp(8), dp(14), dp(8));
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f);
        lp.rightMargin = dp(8);
        tv.setLayoutParams(lp);
        return tv;
    }

    public LinearLayout switchRow(Context ctx, String label, boolean checked, Switch.OnCheckedChangeListener listener) {
        LinearLayout row = new LinearLayout(ctx);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(0, dp(8), 0, dp(8));

        TextView tv = new TextView(ctx);
        tv.setText(label);
        tv.setTextColor(onSurface);
        tv.setTextSize(TypedValue.COMPLEX_UNIT_SP, 15);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f);
        tv.setLayoutParams(lp);

        Switch sw = new Switch(ctx);
        sw.setChecked(checked);
        sw.setOnCheckedChangeListener(listener);

        row.addView(tv);
        row.addView(sw);
        return row;
    }

    public View divider(Context ctx) {
        View v = new View(ctx);
        v.setBackgroundColor(outlineVariant);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, Math.max(1, dp(1)));
        lp.topMargin = dp(4);
        lp.bottomMargin = dp(4);
        v.setLayoutParams(lp);
        return v;
    }
}
