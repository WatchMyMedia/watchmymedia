package playback

import (
	"cmp"
	"strings"
)

// AudioLanguage is the BCP 47 tag a master declares for audio in the ISO
// 639 language lang, as a file or a broadcast names it: BCP47's when it
// knows the code, the code itself when it is one of ISO 639's (a language
// BCP47 doesn't map is still not English), and undetermined when the
// source names none.
func AudioLanguage(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if (len(lang) != 2 && len(lang) != 3) || strings.Trim(lang, "abcdefghijklmnopqrstuvwxyz") != "" {
		return UndeterminedLanguage
	}
	return cmp.Or(BCP47(lang), lang)
}

// BCP47 turns ffprobe's ISO 639-2 language codes into the BCP 47 tags HLS
// wants ("eng" is "en"). Unknown codes are dropped rather than guessed.
func BCP47(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if len(lang) == 2 {
		return lang
	}
	return iso6392[lang]
}

var iso6392 = map[string]string{
	"ara": "ar", "bul": "bg", "cat": "ca", "ces": "cs", "cze": "cs", "chi": "zh", "zho": "zh", "dan": "da", "deu": "de", "ger": "de",
	"ell": "el", "gre": "el", "eng": "en", "est": "et", "fas": "fa", "per": "fa", "fin": "fi", "fra": "fr", "fre": "fr", "heb": "he",
	"hin": "hi", "hrv": "hr", "hun": "hu", "ind": "id", "isl": "is", "ice": "is", "ita": "it", "jpn": "ja", "kor": "ko", "lav": "lv",
	"lit": "lt", "may": "ms", "msa": "ms", "nld": "nl", "dut": "nl", "nor": "no", "nob": "nb", "nno": "nn", "pol": "pl", "por": "pt",
	"ron": "ro", "rum": "ro", "rus": "ru", "slk": "sk", "slo": "sk", "slv": "sl", "spa": "es", "srp": "sr", "swe": "sv", "tam": "ta",
	"tel": "te", "tha": "th", "tur": "tr", "ukr": "uk", "urd": "ur", "vie": "vi", "fil": "fil", "tgl": "tl", "ben": "bn", "mal": "ml",
}

// LanguageName is the English name of a BCP 47 language BCP47 gives, ""
// for one it doesn't know.
func LanguageName(tag string) string { return languageNames[tag] }

var languageNames = map[string]string{
	"ar": "Arabic", "bg": "Bulgarian", "ca": "Catalan", "cs": "Czech", "zh": "Chinese", "da": "Danish", "de": "German", "el": "Greek",
	"en": "English", "et": "Estonian", "fa": "Persian", "fi": "Finnish", "fr": "French", "he": "Hebrew", "hi": "Hindi", "hr": "Croatian",
	"hu": "Hungarian", "id": "Indonesian", "is": "Icelandic", "it": "Italian", "ja": "Japanese", "ko": "Korean", "lv": "Latvian",
	"lt": "Lithuanian", "ms": "Malay", "nl": "Dutch", "no": "Norwegian", "nb": "Norwegian Bokmål", "nn": "Norwegian Nynorsk",
	"pl": "Polish", "pt": "Portuguese", "ro": "Romanian", "ru": "Russian", "sk": "Slovak", "sl": "Slovenian", "es": "Spanish",
	"sr": "Serbian", "sv": "Swedish", "ta": "Tamil", "te": "Telugu", "th": "Thai", "tr": "Turkish", "uk": "Ukrainian", "ur": "Urdu",
	"vi": "Vietnamese", "fil": "Filipino", "tl": "Tagalog", "bn": "Bengali", "ml": "Malayalam",
}
