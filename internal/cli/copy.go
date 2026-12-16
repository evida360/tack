package cli

// entry is one catalog row: the English text and any additional locales.
type entry struct {
	EN      string
	Locales map[string]string
}

// fa returns the Persian text of a catalog row; an empty string means the row is
// English-only. More locales can be added beside "fa" in the map.
func fa(text string) map[string]string {
	if text == "" {
		return nil
	}
	return map[string]string{"fa": text}
}

// text returns the row in lang, falling back to English.
func (e entry) text(lang string) string {
	if lang != "en" {
		if s := e.Locales[lang]; s != "" {
			return s
		}
	}
	return e.EN
}

// catalog returns BLUEPRINT §11 SCR-02…09 verbatim, keyed by CP-ID with {name} placeholders.

func catalog() map[string]entry {
	return map[string]entry{
		"CP-SCR02-1":  {EN: "Checking tack with provider {provider} and model {model}", Locales: fa("بررسی tack با ارائه\u200cدهندهٔ {provider} و مدل {model}")},
		"CP-SCR02-2":  {EN: "✔ Configuration loaded: {path}", Locales: fa("✔ تنظیمات خوانده شد: {path}")},
		"CP-SCR02-3":  {EN: "✘ No configuration found. Create one with: tack doctor --init", Locales: fa("✘ تنظیماتی پیدا نشد. یک نمونه بسازید: tack doctor --init")},
		"CP-SCR02-4":  {EN: "✔ Reached {host} in {ms} ms", Locales: fa("✔ اتصال به {host} برقرار شد ({ms} میلی\u200cثانیه)")},
		"CP-SCR02-5":  {EN: "✘ Could not reach {host}: {reason}. Check the network or base URL.", Locales: fa("✘ به {host} وصل نشد: {reason}. اینترنت یا base URL را بررسی کنید")},
		"CP-SCR02-6":  {EN: "✔ Credentials accepted", Locales: fa("✔ کلید پذیرفته شد")},
		"CP-SCR02-7":  {EN: "✘ The provider rejected the key. Check {env}.", Locales: fa("✘ ارائه\u200cدهنده کلید را نپذیرفت. متغیر {env} را بررسی کنید")},
		"CP-SCR02-8":  {EN: "✔ Model {model} answered", Locales: fa("✔ مدل {model} پاسخ داد")},
		"CP-SCR02-9":  {EN: "✘ Model {model} was not found. See exact names with: tack models", Locales: fa("✘ مدل {model} پیدا نشد. نام دقیق را با tack models ببینید")},
		"CP-SCR02-10": {EN: "✔ Tool calling works", Locales: fa("✔ فراخوانی ابزار کار می\u200cکند")},
		"CP-SCR02-11": {EN: "✘ This model did not call the test tool correctly. Choose another model for agents.", Locales: fa("✘ این مدل ابزار آزمایشی را درست صدا نزد. برای agent مدل دیگری انتخاب کنید")},
		"CP-SCR02-12": {EN: "All checks passed. This check cost ${cost}.", Locales: fa("همه\u200cچیز آماده است. هزینهٔ این بررسی: {cost} دلار")},
		"CP-SCR02-13": {EN: "{n} checks failed. Fix the first ✘ and run again.", Locales: fa("{n} مورد ناموفق بود. اولین ✘ را درست کنید و دوباره اجرا کنید")},
		"CP-SCR02-14": {EN: "The provider did not report a cost.", Locales: fa("هزینه را ارائه\u200cدهنده گزارش نکرد")},
		"CP-SCR02-15": {EN: "• Skipped because an earlier check failed", Locales: fa("• رد شد چون مرحلهٔ قبل ناموفق بود")},
		"CP-SCR02-16": {EN: "✘ Model {model} did not answer: {code}: {message}", Locales: fa("✘ مدل {model} پاسخ نداد: {code} — {message}")},
		"CP-SCR03-1":  {EN: "Chatting with {model} via {provider}. Type /exit to quit.", Locales: fa("گفت\u200cوگو با {model} از {provider}. برای خروج /exit بنویسید")},
		"CP-SCR03-2":  {EN: ">", Locales: fa(">")},
		"CP-SCR03-3":  {EN: "• tool {name}", Locales: fa("• ابزار {name}")},
		"CP-SCR03-4":  {EN: "✘ tool {name} failed", Locales: fa("✘ ابزار {name} خطا داد")},
		"CP-SCR03-5":  {EN: "{turns} turns, {tokens} tokens, ${cost}", Locales: fa("{turns} نوبت، {tokens} توکن، {cost} دلار")},
		"CP-SCR03-6":  {EN: "✘ Run stopped: {code}", Locales: fa("✘ اجرا متوقف شد: {code}")},
		"CP-SCR03-7":  {EN: "Run canceled", Locales: fa("اجرا لغو شد")},
		"CP-SCR03-8":  {EN: "Resuming session {id}", Locales: fa("ادامهٔ session {id}")},
		"CP-SCR03-9":  {EN: "New session {id}. Continue it later with --resume {id}.", Locales: fa("session تازه {id}. برای ادامه در دفعهٔ بعد: --resume {id}")},
		"CP-SCR04-1":  {EN: "{turns} turns, {tokens} tokens, ${cost}", Locales: fa("{turns} نوبت، {tokens} توکن، {cost} دلار")},
		"CP-SCR04-2":  {EN: "error: {code}: {message}", Locales: fa("خطا: {code} — {message}")},
		"CP-SCR04-3":  {EN: "No input given. Pass the message after run or pipe it on stdin.", Locales: fa("متنی برای اجرا داده نشد. پیام را بعد از run بنویسید یا از stdin بدهید")},
		"CP-SCR04-4":  {EN: "Structured output written to {path}", Locales: fa("خروجی ساختاریافته در {path} ذخیره شد")},
		"CP-SCR05-1":  {EN: "Running {cases} cases on {models} models, {reps} times each; cost cap ${max}", Locales: fa("اجرای {cases} مورد روی {models} مدل، هر کدام {reps} بار؛ سقف هزینه {max} دلار")},
		"CP-SCR05-2":  {EN: "✔ {case} ({model})", Locales: fa("✔ {case} ({model})")},
		"CP-SCR05-3":  {EN: "✘ {case} ({model}): {reason}", Locales: fa("✘ {case} ({model}): {reason}")},
		"CP-SCR05-4":  {EN: "Cost cap reached after {done} cases", Locales: fa("سقف هزینه پر شد؛ {done} مورد اجرا شد")},
		"CP-SCR05-5":  {EN: "{passed} of {total} cases passed; total cost ${cost}", Locales: fa("{passed} از {total} مورد موفق؛ هزینهٔ کل {cost} دلار")},
		"CP-SCR05-6":  {EN: "Report: {path}", Locales: fa("گزارش: {path}")},
		"CP-SCR05-7":  {EN: "This run used the scripted model. Set TACK_LIVE=1 for a live run.", Locales: fa("این اجرا با مدل ساختگی بود. برای اجرای واقعی TACK_LIVE=1 را تنظیم کنید")},
		"CP-SCR06-1":  {EN: "ID  PROVIDER  MATCH  CONTEXT  MAX-OUT  TOOLS  PARALLEL  REASONING  CACHE  EFFORT  PRICE-IN/OUT", Locales: fa("")},
		"CP-SCR06-2":  {EN: "No profile for {model}; conservative defaults apply.", Locales: fa("پروفایلی برای {model} نیست؛ تنظیمات محافظه\u200cکارانه به کار می\u200cرود")},
		"CP-SCR06-3":  {EN: "To list OpenRouter models: tack models --provider openrouter --remote", Locales: fa("برای دیدن مدل\u200cهای OpenRouter: tack models --provider openrouter --remote")},
		"CP-SCR07-1":  {EN: "tack code with {model} — mode {mode}. Help: /help", Locales: fa("tack code با {model} — حالت {mode}. راهنما: /help")},
		"CP-SCR07-2":  {EN: "Allow {tool}? {summary} [y yes / n no / a always for this pattern]", Locales: fa("اجازه می\u200cدهید {tool} اجرا شود؟ {summary} [y بله / n نه / a همیشه برای این الگو]")},
		"CP-SCR07-3":  {EN: "Not run; the model was told.", Locales: fa("اجرا نشد؛ به مدل اطلاع داده شد")},
		"CP-SCR07-4":  {EN: "Run this plan? [y/n]", Locales: fa("این برنامه اجرا شود؟ [y/n]")},
		"CP-SCR07-5":  {EN: "Checkpoints:", Locales: fa("نقطه\u200cهای بازگشت:")},
		"CP-SCR07-6":  {EN: "Restored checkpoint {n} ({files} files).", Locales: fa("فایل\u200cها به نقطهٔ {n} برگشتند ({files} فایل)")},
		"CP-SCR07-7":  {EN: "Commands run in a sandbox; writes allowed only inside {root}.", Locales: fa("فرمان\u200cها در sandbox اجرا می\u200cشوند؛ نوشتن فقط داخل {root}")},
		"CP-SCR07-8":  {EN: "The sandbox blocked this: {reason}", Locales: fa("sandbox جلوی این کار را گرفت: {reason}")},
		"CP-SCR07-9":  {EN: "Loaded instructions: {files}", Locales: fa("دستورالعمل\u200cها بارگذاری شد: {files}")},
		"CP-SCR07-10": {EN: "Background task {id} finished (exit {code}).", Locales: fa("کار پس\u200cزمینهٔ {id} تمام شد (کد خروج {code})")},
		"CP-SCR07-11": {EN: "Commands: /help, /mode, /plan, /tasks, /rewind, /compact, /resume, /exit", Locales: fa("فرمان\u200cها: /help، /mode، /plan، /tasks، /rewind، /compact، /resume، /exit")},
		"CP-SCR07-12": {EN: "Mode changed to {mode}", Locales: fa("حالت به {mode} تغییر کرد")},
		"CP-SCR07-13": {EN: "No checkpoints yet", Locales: fa("هنوز نقطهٔ بازگشتی ثبت نشده است")},
		"CP-SCR07-14": {EN: "The conversation continues from checkpoint {n} in new session {id}", Locales: fa("گفت\u200cوگو از نقطهٔ {n} در session تازهٔ {id} ادامه پیدا می\u200cکند")},
		"CP-SCR07-15": {EN: "Conversation compacted ({tokens} tokens)", Locales: fa("گفت\u200cوگو خلاصه شد ({tokens} توکن)")},
		"CP-SCR07-16": {EN: "Recent sessions in this project:", Locales: fa("sessionهای اخیر این پروژه:")},
		"CP-SCR07-17": {EN: "! Sandbox unavailable: {reason}. Commands run without a sandbox and only with permission.", Locales: fa("! sandbox در دسترس نیست: {reason}. فرمان\u200cها بدون sandbox و فقط با اجازه اجرا می\u200cشوند")},
		"CP-SCR07-18": {EN: "Proposed plan:", Locales: fa("برنامهٔ پیشنهادی:")},
		"CP-SCR07-19": {EN: "What should change?", Locales: fa("چه چیزی تغییر کند؟")},
		"CP-SCR07-20": {EN: "• {tool} {summary}", Locales: fa("• {tool} {summary}")},
		"CP-SCR07-21": {EN: "Allow {tool}? {summary} [y yes / n no]", Locales: fa("اجازه می\u200cدهید {tool} اجرا شود؟ {summary} [y بله / n نه]")},
		"CP-SCR07-22": {EN: "Files restored, but the conversation cannot go back past a compaction", Locales: fa("فایل\u200cها برگشتند، اما گفت\u200cوگو را نمی\u200cشود به قبل از خلاصه\u200cسازی برگرداند")},
		"CP-SCR07-23": {EN: "• [{mark}] {title}", Locales: fa("• [{mark}] {title}")},
		"CP-SCR07-24": {EN: "{n}. {label} ({files} files, {time})", Locales: fa("{n}. {label} ({files} فایل، {time})")},
		"CP-SCR07-25": {EN: "Checkpoint number (empty to cancel):", Locales: fa("شمارهٔ نقطهٔ بازگشت (خالی برای لغو):")},
		"CP-SCR07-26": {EN: "{id} — {time}", Locales: fa("{id} — {time}")},
		"CP-SCR07-27": {EN: "This folder has its own settings ({items}). Do you trust it? If not, only its restrictions apply [y yes / n no]", Locales: fa("این پوشه تنظیمات خودش را دارد ({items}). به آن اعتماد می\u200cکنید؟ اگر نه، فقط محدودیت\u200cهایش اعمال می\u200cشود [y بله / n نه]")},
		"CP-SCR07-28": {EN: "! This folder's settings ({items}) were not applied because the folder is not trusted", Locales: fa("! تنظیمات این پوشه ({items}) اعمال نشد، چون به آن اعتماد نشده است")},
		"CP-SCR08-1":  {EN: "the provider rejected the credentials", Locales: fa("ارائه\u200cدهنده کلید را نپذیرفت")},
		"CP-SCR08-2":  {EN: "the provider is rate limiting requests", Locales: fa("ارائه\u200cدهنده تعداد درخواست\u200cها را محدود کرده است")},
		"CP-SCR08-3":  {EN: "the model is unavailable after retries", Locales: fa("مدل بعد از چند تلاش در دسترس نبود")},
		"CP-SCR08-4":  {EN: "the model did not submit output that matches the schema", Locales: fa("مدل خروجی مطابق قالب نداد")},
		"CP-SCR08-5":  {EN: "the run reached its turn limit", Locales: fa("اجرا به سقف نوبت\u200cها رسید")},
		"CP-SCR08-6":  {EN: "the run was canceled", Locales: fa("اجرا لغو شد")},
		"CP-SCR08-7":  {EN: "the run timed out", Locales: fa("زمان اجرا تمام شد")},
		"CP-SCR08-8":  {EN: "the run reached its budget", Locales: fa("اجرا به سقف بودجه رسید")},
		"CP-SCR08-9":  {EN: "the model declined the request", Locales: fa("مدل درخواست را رد کرد")},
		"CP-SCR08-10": {EN: "the conversation does not fit the model's context window", Locales: fa("گفت\u200cوگو در ظرفیت مدل جا نمی\u200cشود")},
		"CP-SCR08-11": {EN: "another run is using this session", Locales: fa("اجرای دیگری روی این session در جریان است")},
		"CP-SCR08-12": {EN: "a hook blocked the run", Locales: fa("یک hook اجرا را متوقف کرد")},
		"CP-SCR08-13": {EN: "the request is invalid", Locales: fa("درخواست نامعتبر است")},
		"CP-SCR08-14": {EN: "an internal error stopped the run", Locales: fa("یک خطای داخلی اجرا را متوقف کرد")},
		"CP-SCR09-1":  {EN: "Usage: tack <command> [flags] — commands: doctor, chat, run, eval, models, code, version, help", Locales: fa("استفاده: tack <فرمان> [پارامترها] — فرمان\u200cها: doctor، chat، run، eval، models، code، version، help")},
		"CP-SCR09-2":  {EN: "Unknown command: {cmd}. See: tack help", Locales: fa("فرمان ناشناخته: {cmd}. فهرست فرمان\u200cها: tack help")},
		"CP-SCR09-3":  {EN: "Bad flag: {detail}", Locales: fa("پارامتر نادرست: {detail}")},
		"CP-SCR09-4":  {EN: "tack {version} ({commit}, {goversion})", Locales: fa("")},
	}
}
