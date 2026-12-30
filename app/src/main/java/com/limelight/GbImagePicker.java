package com.limelight;

import android.Manifest;
import android.app.Activity;
import android.content.ContentUris;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.graphics.Bitmap;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.MediaStore;
import android.util.Size;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.BaseAdapter;
import android.widget.FrameLayout;
import android.widget.GridView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.limelight.utils.UiHelper;

import java.util.ArrayList;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Controller-friendly image picker: the phone's photos in a grid. D-pad moves, A picks, B goes back.
 * Returns the chosen image's Uri like ACTION_GET_CONTENT does, so callers read data.getData().
 */
public class GbImagePicker extends Activity {
    static final String EXTRA_TITLE = "title";
    private static final int PERM = 1, SYSTEM_PICKER = 2;

    private final ArrayList<Uri> images = new ArrayList<>();
    private final ExecutorService pool = Executors.newFixedThreadPool(3);
    private final Handler main = new Handler(Looper.getMainLooper());
    private GridView grid;
    private TextView empty;
    private float dp;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        dp = getResources().getDisplayMetrics().density;
        UiHelper.gbImmersive(this);

        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setBackgroundColor(GbSheet.FLOOR);
        root.setPadding(px(28), px(18), px(28), 0);

        LinearLayout top = new LinearLayout(this);
        top.setGravity(Gravity.CENTER_VERTICAL);
        TextView title = text(getIntent().getStringExtra(EXTRA_TITLE) != null ? getIntent().getStringExtra(EXTRA_TITLE) : "Escolher imagem", 18, true, GbSheet.TEXT);
        top.addView(title, new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1));
        TextView other = text("Outro app…", 13, true, GbSheet.TEXT);
        other.setPadding(px(14), px(8), px(14), px(8));
        GradientDrawable obg = new GradientDrawable();
        obg.setCornerRadius(px(100));
        obg.setColor(GbSheet.SHEET_2);
        other.setBackground(obg);
        other.setFocusable(true);
        other.setOnFocusChangeListener((v, f) -> obg.setStroke(f ? px(3) : 0, GbSheet.TEXT));
        other.setOnClickListener(v -> startActivityForResult(new Intent(Intent.ACTION_GET_CONTENT).setType("image/*")
                .addCategory(Intent.CATEGORY_OPENABLE), SYSTEM_PICKER));
        top.addView(other);
        TextView hint = text("   A Escolher   B Voltar", 12, true, GbSheet.DIM);
        top.addView(hint);
        root.addView(top);

        FrameLayout body = new FrameLayout(this);
        grid = new GridView(this);
        grid.setNumColumns(GridView.AUTO_FIT);
        grid.setColumnWidth(px(170));
        grid.setHorizontalSpacing(px(12));
        grid.setVerticalSpacing(px(12));
        grid.setStretchMode(GridView.STRETCH_COLUMN_WIDTH);
        grid.setPadding(0, px(14), 0, px(20));
        grid.setClipToPadding(false);
        grid.setSelector(new android.graphics.drawable.ColorDrawable(0)); // focus shown by the cell itself
        grid.setDrawSelectorOnTop(false);
        grid.setAdapter(adapter);
        grid.setOnItemClickListener((p, v, pos, id) -> {
            setResult(RESULT_OK, new Intent().setData(images.get(pos)));
            finish();
        });
        grid.setOnItemSelectedListener(new android.widget.AdapterView.OnItemSelectedListener() {
            private View last; // D-pad selection gets a white ring
            @Override public void onItemSelected(android.widget.AdapterView<?> p, View v, int pos, long id) {
                if (last != null) ring(last, false);
                if (v != null) ring(v, true);
                last = v;
            }
            @Override public void onNothingSelected(android.widget.AdapterView<?> p) {
                if (last != null) ring(last, false);
                last = null;
            }
        });
        body.addView(grid);
        empty = text("", 14, false, GbSheet.DIM);
        empty.setGravity(Gravity.CENTER);
        body.addView(empty, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        root.addView(body, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1));
        setContentView(root);

        String perm = Build.VERSION.SDK_INT >= 33 ? Manifest.permission.READ_MEDIA_IMAGES : Manifest.permission.READ_EXTERNAL_STORAGE;
        if (Build.VERSION.SDK_INT >= 23 && checkSelfPermission(perm) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(new String[]{perm}, PERM);
        } else {
            load();
        }
    }

    @Override
    public void onRequestPermissionsResult(int code, String[] perms, int[] results) {
        super.onRequestPermissionsResult(code, perms, results);
        load(); // with no permission the query returns nothing (or only what the user allowed) and we say so
    }

    @Override
    public void onWindowFocusChanged(boolean hasFocus) {
        super.onWindowFocusChanged(hasFocus);
        if (hasFocus) UiHelper.gbImmersive(this);
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (requestCode == SYSTEM_PICKER && resultCode == RESULT_OK && data != null && data.getData() != null) {
            setResult(RESULT_OK, new Intent().setData(data.getData()));
            finish();
        }
    }

    @Override
    protected void onDestroy() {
        super.onDestroy();
        pool.shutdownNow();
    }

    private void load() {
        pool.execute(() -> {
            ArrayList<Uri> found = new ArrayList<>();
            try (Cursor c = getContentResolver().query(MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
                    new String[]{MediaStore.Images.Media._ID}, null, null, MediaStore.Images.Media.DATE_ADDED + " DESC")) {
                while (c != null && c.moveToNext() && found.size() < 600) {
                    found.add(ContentUris.withAppendedId(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, c.getLong(0)));
                }
            } catch (Exception ignored) {
            }
            main.post(() -> {
                images.clear();
                images.addAll(found);
                adapter.notifyDataSetChanged();
                empty.setText(found.isEmpty() ? "Nenhuma imagem encontrada.\nPermita o acesso às fotos ou use “Outro app…”." : "");
                if (!found.isEmpty()) grid.requestFocus();
            });
        });
    }

    private final BaseAdapter adapter = new BaseAdapter() {
        @Override public int getCount() { return images.size(); }
        @Override public Object getItem(int i) { return images.get(i); }
        @Override public long getItemId(int i) { return i; }

        @Override
        public View getView(int pos, View convert, ViewGroup parent) {
            FrameLayout cell;
            ImageView iv;
            if (convert == null) {
                cell = new FrameLayout(GbImagePicker.this);
                cell.setLayoutParams(new GridView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, px(110)));
                cell.setPadding(px(3), px(3), px(3), px(3));
                iv = new ImageView(GbImagePicker.this);
                iv.setScaleType(ImageView.ScaleType.CENTER_CROP);
                cell.addView(iv);
                ring(cell, false);
            } else {
                cell = (FrameLayout) convert;
                iv = (ImageView) cell.getChildAt(0);
            }
            Uri u = images.get(pos);
            iv.setTag(u);
            iv.setImageBitmap(null);
            iv.setBackgroundColor(GbSheet.SHEET);
            pool.execute(() -> {
                if (iv.getTag() != u) return; // scrolled away before its turn
                Bitmap b = thumb(u);
                main.post(() -> { if (u.equals(iv.getTag())) iv.setImageBitmap(b); });
            });
            return cell;
        }
    };

    private void ring(View v, boolean on) {
        GradientDrawable g = new GradientDrawable();
        g.setCornerRadius(px(8));
        g.setColor(0x00000000);
        if (on) g.setStroke(px(3), GbSheet.TEXT);
        v.setBackground(g);
    }

    private Bitmap thumb(Uri u) {
        try {
            if (Build.VERSION.SDK_INT >= 29) {
                return getContentResolver().loadThumbnail(u, new Size(320, 320), null);
            }
            return MediaStore.Images.Thumbnails.getThumbnail(getContentResolver(), ContentUris.parseId(u),
                    MediaStore.Images.Thumbnails.MINI_KIND, null);
        } catch (Exception e) {
            return null;
        }
    }

    private TextView text(String s, int sp, boolean bold, int color) {
        TextView t = new TextView(this);
        t.setText(s);
        t.setTextSize(TypedValue.COMPLEX_UNIT_SP, sp);
        t.setTextColor(color);
        if (bold) t.setTypeface(android.graphics.Typeface.DEFAULT_BOLD);
        return t;
    }

    private int px(int v) { return Math.round(v * dp); }
}
