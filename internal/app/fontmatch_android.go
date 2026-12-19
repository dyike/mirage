package app

/*
#cgo LDFLAGS: -landroid
#define __ANDROID_UNAVAILABLE_SYMBOLS_ARE_WEAK__ 1
#include <android/font_matcher.h>
#include <android/font.h>
#include <limits.h>
#include <stdio.h>
#include <sys/system_properties.h>

typedef struct {
    char path[PATH_MAX];
    size_t index, count;
    uint32_t tags[32];
    float values[32];
} FontMatch;

// Older Android releases use fonts.xml instead.
static int matchFont(uint16_t ch, int weight, FontMatch *out) {
    if (__builtin_available(android 29, *)) {
        AFontMatcher *m = AFontMatcher_create();
        if (!m) return 0;
        char locale[PROP_VALUE_MAX] = {0};
        if (!__system_property_get("persist.sys.locale", locale))
            __system_property_get("ro.product.locale", locale);
        if (*locale) AFontMatcher_setLocales(m, locale);
        AFontMatcher_setStyle(m, weight, false);
        AFont *f = AFontMatcher_match(m, "sans-serif", &ch, 1, NULL);
        if (f) {
            const char *path = AFont_getFontFilePath(f);
            if (path) snprintf(out->path, sizeof(out->path), "%s", path);
            out->index = AFont_getCollectionIndex(f);
            out->count = AFont_getAxisCount(f);
            if (out->count > 32) out->count = 32;
            for (size_t i = 0; i < out->count; i++) {
                out->tags[i] = AFont_getAxisTag(f, i);
                out->values[i] = AFont_getAxisValue(f, i);
            }
            AFont_close(f);
        }
        AFontMatcher_destroy(m);
        return out->path[0] != 0;
    }
    return 0;
}
*/
import "C"

import (
	"github.com/dyike/keel/gio/font"
	gotext "github.com/dyike/keel/typesetting/font"
)

func matchAndroidFont(ch rune, w font.Weight) androidFontMatch {
	var m C.FontMatch
	if C.matchFont(C.uint16_t(ch), C.int(400+int(w)), &m) == 0 {
		return androidFontMatch{}
	}
	result := androidFontMatch{path: C.GoString(&m.path[0]), index: int(m.index)}
	for i := 0; i < int(m.count); i++ {
		result.axes = append(result.axes, gotext.Variation{Tag: gotext.Tag(m.tags[i]), Value: float32(m.values[i])})
	}
	return result
}
