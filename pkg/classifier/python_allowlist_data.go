package classifier

import "strings"

// Allowlist tables for AnalyzePythonBody. Adding an entry widens what is auto-allowed:
// every name must be unable to execute code, spawn a process, touch the network, or
// mutate the filesystem on any receiver the script can reach.

func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

// allowedBuiltins are the only builtin names a script may reference. type, getattr,
// vars, open, input, super, hasattr and friends are deliberately absent.
var allowedBuiltins = words(`len range print str int float bool list dict set frozenset tuple
	sorted reversed enumerate zip map filter min max sum abs any all isinstance issubclass
	repr format round divmod iter next slice bytes ord chr hex oct bin pow hash callable
	complex ascii object property staticmethod classmethod NotImplemented
	Exception BaseException ValueError KeyError IndexError TypeError RuntimeError
	StopIteration ZeroDivisionError AttributeError NotImplementedError AssertionError
	ArithmeticError LookupError OSError IOError FileNotFoundError PermissionError
	UnicodeDecodeError UnicodeEncodeError KeyboardInterrupt SystemExit OverflowError`)

// pythonBuiltinNames is every name the interpreter provides in builtins (CPython 3.13
// plus site-injected names). A script may not bind any of them unless allowlisted, so a
// builtin name can never be shadowed in one scope while meaning the builtin in another.
var pythonBuiltinNames = words(`ArithmeticError AssertionError AttributeError BaseException
	BaseExceptionGroup BlockingIOError BrokenPipeError BufferError BytesWarning
	ChildProcessError ConnectionAbortedError ConnectionError ConnectionRefusedError
	ConnectionResetError DeprecationWarning EOFError Ellipsis EncodingWarning
	EnvironmentError Exception ExceptionGroup False FileExistsError FileNotFoundError
	FloatingPointError FutureWarning GeneratorExit IOError ImportError ImportWarning
	IndentationError IndexError InterruptedError IsADirectoryError KeyError
	KeyboardInterrupt LookupError MemoryError ModuleNotFoundError NameError None
	NotADirectoryError NotImplemented NotImplementedError OSError OverflowError
	PendingDeprecationWarning PermissionError ProcessLookupError PythonFinalizationError
	RecursionError ReferenceError ResourceWarning RuntimeError RuntimeWarning
	StopAsyncIteration StopIteration SyntaxError SyntaxWarning SystemError SystemExit
	TabError TimeoutError True TypeError UnboundLocalError UnicodeDecodeError
	UnicodeEncodeError UnicodeError UnicodeTranslateError UnicodeWarning UserWarning
	ValueError Warning WindowsError ZeroDivisionError abs aiter all anext any ascii bin
	bool breakpoint bytearray bytes callable chr classmethod compile complex copyright
	credits delattr dict dir divmod enumerate eval exec exit filter float format
	frozenset getattr globals hasattr hash help hex id input int isinstance issubclass
	iter len license list locals map max memoryview min next object oct open ord pow
	print property quit range repr reversed round set setattr slice sorted staticmethod
	str sum super tuple type vars zip`)

// modulePairs maps each importable module to the attributes a script may use from it,
// either as module.attr or via `from module import attr`. Only functions, classes and
// constants that cannot execute code, spawn a process, use the network or write files.
// Arbitrary file READS are allowed (pathlib read_text/glob, argparse fromfile_prefix_chars).
var modulePairs = map[string]map[string]bool{
	"json":        words("loads load dumps dump JSONDecodeError"),
	"re":          words("compile match search fullmatch findall finditer sub subn split escape error I IGNORECASE M MULTILINE S DOTALL X VERBOSE A ASCII"),
	"collections": words("Counter defaultdict deque OrderedDict namedtuple"),
	"itertools": words(`chain combinations combinations_with_replacement count cycle groupby islice
		permutations product repeat starmap takewhile dropwhile zip_longest accumulate compress
		filterfalse tee pairwise batched`),
	"math": words(`sqrt floor ceil log log2 log10 exp pow sin cos tan atan atan2 asin acos pi e inf nan
		tau gcd lcm factorial comb perm isclose isnan isinf fabs fsum hypot degrees radians trunc
		prod copysign fmod isqrt`),
	"statistics": words(`mean fmean median median_low median_high mode multimode stdev pstdev variance
		pvariance quantiles geometric_mean harmonic_mean`),
	"datetime":    words("datetime date time timedelta timezone UTC MINYEAR MAXYEAR"),
	"time":        words("time sleep monotonic perf_counter strftime localtime gmtime mktime strptime"),
	"calendar":    words("timegm"),
	"string":      words("ascii_letters ascii_lowercase ascii_uppercase digits hexdigits octdigits punctuation printable whitespace capwords"),
	"textwrap":    words("dedent indent wrap fill shorten"),
	"argparse":    words("ArgumentParser Namespace ArgumentTypeError RawTextHelpFormatter RawDescriptionHelpFormatter ArgumentDefaultsHelpFormatter SUPPRESS REMAINDER"),
	"csv":         words("reader writer DictReader DictWriter QUOTE_ALL QUOTE_MINIMAL QUOTE_NONNUMERIC QUOTE_NONE excel Error"),
	"pathlib":     words("Path PurePath PurePosixPath"),
	"sys":         words("argv stdin stdout stderr exit maxsize version version_info platform byteorder"),
	"heapq":       words("heappush heappop heapify nlargest nsmallest heappushpop heapreplace merge"),
	"bisect":      words("bisect bisect_left bisect_right insort insort_left insort_right"),
	"decimal":     words("Decimal ROUND_HALF_UP ROUND_HALF_EVEN ROUND_DOWN ROUND_UP ROUND_FLOOR ROUND_CEILING InvalidOperation"),
	"fractions":   words("Fraction"),
	"hashlib":     words("md5 sha1 sha224 sha256 sha384 sha512 blake2b blake2s sha3_256 sha3_512"),
	"base64":      words("b64encode b64decode urlsafe_b64encode urlsafe_b64decode b32encode b32decode b16encode b16decode"),
	"unicodedata": words("normalize category name numeric east_asian_width"),
	"functools":   words("reduce cmp_to_key"),
	"operator":    words("itemgetter add sub mul truediv floordiv mod neg eq ne lt le gt ge getitem index contains"),
	"pprint":      words("pprint pformat pp"),
	"copy":        words("copy deepcopy"),
	"random":      words("random randint choice choices shuffle sample seed uniform randrange"),
	"uuid":        words("uuid4 UUID"),
	"shlex":       words("split quote join"),
	"html":        words("escape unescape"),
	"difflib":     words("unified_diff context_diff ndiff SequenceMatcher get_close_matches"),
	"struct":      words("pack unpack calcsize"),
	"glob":        words("glob iglob"),
	"ast":         words("literal_eval"),
	"typing":      words("List Dict Set FrozenSet Tuple Optional Any Union Iterable Iterator Sequence Mapping Callable"),
}

// Interpreter assumption: the tables were audited against CPython 3.11 through 3.15
// (every safeMethods name present on the pathlib/str/containers/argparse classes was
// diffed per version). Newer-only names that matter: Path.walk (read-only), int/Fraction
// is_integer, date.strptime. Path.copy (3.14) writes a file but needs a target argument,
// and approveCallAttr admits .copy only with zero arguments, so it raises TypeError.
// Path.move, copy_into, move_into, full_match are deliberately absent from safeMethods.
// Re-run that diff when adding a method name or supporting a newer interpreter.

// allowedModules is the set of modules `import X` may name (derived from modulePairs).
var allowedModules = func() map[string]bool {
	out := make(map[string]bool, len(modulePairs))
	for m := range modulePairs {
		out[m] = true
	}
	return out
}()

// safeMethods are the attribute names allowed on any receiver that is not an imported
// module. Each must be harmless on every type the script can construct: builtin
// containers and strings, the allowlisted classes above, sys.stdin/stdout/stderr, and
// user classes. Mutators of the filesystem (write_text, unlink, mkdir, rename, open,
// chmod, touch, symlink_to, ...) are absent; replace, copy and format are admitted by
// call shape in approveCallAttr and are not listed here.
var safeMethods = words(`
	capitalize casefold center count encode endswith expandtabs find index isalnum isalpha
	isascii isdecimal isdigit isidentifier islower isnumeric isprintable isspace istitle
	isupper join ljust lower lstrip maketrans partition removeprefix removesuffix rfind
	rindex rjust rpartition rsplit rstrip split splitlines startswith strip swapcase title
	translate upper zfill decode hex fromhex
	append extend insert remove pop sort reverse clear get items keys values popitem
	setdefault update fromkeys add discard union intersection difference
	symmetric_difference issubset issuperset isdisjoint intersection_update difference_update
	most_common elements subtract total appendleft popleft extendleft rotate
	bit_length to_bytes from_bytes is_integer real imag conjugate as_integer_ratio
	numerator denominator quantize
	match search fullmatch findall finditer sub subn group groups groupdict start end span
	expand pattern flags ratio get_opcodes get_matching_blocks
	now today utcnow fromtimestamp utcfromtimestamp fromisoformat strptime strftime isoformat
	date time weekday isoweekday timestamp total_seconds year month day hour minute second
	microsecond days seconds combine astimezone toordinal fromordinal isocalendar timetuple utc
	read_text read_bytes exists is_file is_dir is_symlink iterdir glob rglob resolve absolute
	expanduser joinpath relative_to is_relative_to with_suffix with_name with_stem as_posix
	readlink samefile stat walk cwd home name stem suffix suffixes parent parents parts
	anchor drive root st_size st_mtime st_ctime st_atime st_mode
	write writelines flush read readline readlines
	add_argument parse_args parse_known_args add_subparsers add_parser
	add_mutually_exclusive_group add_argument_group set_defaults print_help print_usage
	format_help format_usage error exit
	writerow writerows writeheader fieldnames
	hexdigest digest
	args errno strerror filename`)
