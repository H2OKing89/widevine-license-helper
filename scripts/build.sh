#!/usr/bin/env bash
# Build the helper with a pinned Go toolchain and record how it was built.
#
# Usage: scripts/build.sh [--force] [OUTPUT_DIR]
#        scripts/build.sh --verify [OUTPUT_DIR]
#
# Writes OUTPUT_DIR (default: dist/) containing:
#   widevine-license-helper         the executable
#   widevine-license-helper.sha256  its SHA-256, in `sha256sum` format
#   BUILDINFO.txt                   source revision, toolchain, the binary's
#                                   SHA-256 and `go version -m` output
#
# --verify exits 0 only if all of these hold, 1 if any fails to, and 2 for a
# usage error or a missing required tool (flock):
# - the three outputs are regular files;
# - the .sha256 file is exactly the line this script writes for the binary's
#   actual SHA-256, and BUILDINFO.txt has exactly one binary_sha256 line,
#   naming the same hash;
# - no staging directory records a publication that did not finish (one
#   killed or whose rollback failed). Such a set is reported as unresolved
#   even if its hashes agree.
# It holds a shared lock on the destination while checking, so it waits for a
# publication by this script to finish. Matching hashes show that the files
# describe a binary with these bytes; they don't show that the files came from
# the same run or which source was compiled: byte-identical binaries built
# from different commits can't be told apart. Removing an unresolved staging
# directory without restoring or rebuilding discards that evidence.
#
# GOTOOLCHAIN defaults to the currently verified toolchain; set it in the
# environment to build with another. The toolchain may be downloaded once if
# it isn't cached; the module itself has no dependencies to fetch.
#
# Source revision (source_commit in BUILDINFO.txt): the commit checked out,
# with -dirty if git status shows changes, including untracked files, or if
# any file the build compiles or embeds (as `go list` reports it, from the main
# module and from modules replaced by a local directory, plus go.mod, go.sum
# and each such replacement's go.mod) is outside the repository, isn't in
# HEAD, ignored files included, or has raw bytes on disk that differ from its
# HEAD blob. That comparison applies no attributes and runs no clean filters,
# so stale stat data, eol normalization and filters can't hide an edit (a
# checkout converted by eol settings or a smudge filter, such as Git LFS,
# therefore counts as -dirty). The standard library and modules from the
# module cache are not checked. If any index entry is
# marked assume-unchanged or skip-worktree, the revision is unknown. Only this script's untracked
# outputs in the destination and files inside this run's own staging
# directory are ignored; other .build-* directories count. GOWORK is set to
# off, so a go.work file outside the repository can't change the build.
# The status is read before and after the build; if HEAD or the status
# changed, or either can't be read, the revision is recorded as unknown. This
# is not proof of the exact compiled source: an edit that is undone before the
# build finishes, a further change to an already modified file that isn't a
# build input, and inputs
# outside the repository's files (the toolchain, environment such as
# CGO_CFLAGS, C headers and libraries) are not checked.
#
# Trust assumption: the destination directory is writable only by you and
# processes you trust. Within that assumption:
# - The destination is checked against the protected build/ directory, with
#   symlinks resolved, before any directory is created.
# - Before building, an output path that is a symlink (dangling or not), a
#   directory or any other non-regular file is refused, even with --force;
#   without --force any existing output is refused.
# - Outputs are written into a new private staging directory, then published
#   while holding an advisory lock on the destination. The lock serializes
#   concurrent runs of this script only.
# - Without --force each file is published with a hard link, which never
#   replaces an existing name. With --force each file is renamed into place,
#   replacing whatever entry is there (a symlink included) without following
#   it; the previous set is kept as hard links in the staging directory first.
# - If publication fails or is interrupted by INT, TERM or HUP, it is rolled
#   back: the previous set is restored and files this run published are
#   removed. Removal first renames the entry into the staging directory and
#   deletes it there only if it is the exact file (device and inode) this run
#   created; anything else is put back without replacing a name, or kept in
#   the staging directory and reported. A private link to each new file is
#   kept in the staging directory until publication or rollback ends, so its
#   inode can't be reused by another file in the meantime.
# - If rollback cannot complete, the staging directory (backups in .prev,
#   set-aside entries in .quarantine) is kept and its location reported.
#
# Not guaranteed:
# - SIGKILL, a crash or power loss during publication can leave a mixed set
#   and a staging directory with a .publishing marker; --verify then reports
#   the destination as unresolved, even if the hashes agree. With --force the
#   previous set is in .prev only once all its backups were made; an
#   interruption while they are being made leaves .prev partial, but the
#   destination unchanged. Without --force there is no .prev. Nothing is
#   fsynced, so after power loss files may also be empty or missing.
# - Another process writing to the destination without using this script is
#   not coordinated by the lock. With --force its entries may be replaced, and
#   a mixed set is possible; --verify can't detect one whose hashes agree. If the destination is
#   writable by others, none of the guarantees above hold.
#
# Requires bash 4, GNU coreutils (`ln -T`, `mv -T`, `stat -c`) and util-linux
# `flock`.
set -euo pipefail

VERIFIED_TOOLCHAIN=go1.26.11
NAME=widevine-license-helper
OUTPUTS=("$NAME" "$NAME.sha256" BUILDINFO.txt)

refuse() {
    echo "refusing: $*" >&2
    exit 2
}

usage() {
    echo "usage: scripts/build.sh [--force] [OUTPUT_DIR]" >&2
    echo "       scripts/build.sh --verify [OUTPUT_DIR]" >&2
    exit 2
}

mode=build
force=0
case "${1:-}" in
    --force) force=1; shift ;;
    --verify) mode=verify; shift ;;
    -h|--help) usage ;;
esac
if [ "$#" -gt 1 ]; then
    usage
fi

# Preserve trailing newlines in physical paths: command substitution removes
# them unless a non-newline sentinel follows the command's output.
SCRIPT_DIR=$(dirname -- "$0" && printf '.')
SCRIPT_DIR=${SCRIPT_DIR%$'\n'.}
ROOT=$(cd "$SCRIPT_DIR/.." && pwd -P && printf '.')
ROOT=${ROOT%$'\n'.}

stdin_sha256() {
    if command -v sha256sum >/dev/null; then
        sha256sum | awk '{print $1}'
    else
        shasum -a 256 | awk '{print $1}'
    fi
}

file_sha256() {
    stdin_sha256 < "$1"
}

# verify DIR: exit status 0 if DIR holds one complete, self-consistent set.
verify() {
    local dir=$1 f hash complete=1 s
    if [ ! -d "$dir" ]; then
        echo "incomplete: $dir is not a directory" >&2
        return 1
    fi
    command -v flock >/dev/null || refuse "util-linux 'flock' is required"
    # Shared lock until every check is done: a publication by this script
    # can't start or be in progress while the set is read. A directory that
    # can't be opened (permissions) is incomplete, not a silent errexit.
    if ! exec 8<"$dir"; then
        echo "incomplete: cannot open $dir for the publication lock" >&2
        return 1
    fi
    if ! flock -s -w 600 8; then
        echo "incomplete: timed out waiting for the publication lock on $dir" >&2
        return 1
    fi
    for f in "${OUTPUTS[@]}"; do
        if [ -L "$dir/$f" ] || [ ! -f "$dir/$f" ]; then
            echo "incomplete: $dir/$f is missing or not a regular file" >&2
            complete=0
        fi
    done
    if [ "$complete" -eq 1 ]; then
        hash=$(file_sha256 "$dir/$NAME")
        # Exactly the line this script writes, and nothing else. Compared by
        # hash over the raw bytes: command substitution would drop NUL bytes.
        if [ "$(file_sha256 "$dir/$NAME.sha256")" != "$(printf '%s  %s\n' "$hash" "$NAME" | stdin_sha256)" ]; then
            echo "incomplete: $NAME.sha256 does not match $NAME" >&2
            complete=0
        fi
        # Exactly one binary_sha256 line, naming this binary.
        if [ "$(grep -c '^binary_sha256:' "$dir/BUILDINFO.txt" || true)" != 1 ] \
            || ! grep -qxF "binary_sha256: $hash" "$dir/BUILDINFO.txt"; then
            echo "incomplete: BUILDINFO.txt does not describe $NAME" >&2
            complete=0
        fi
    fi
    for s in "$dir"/.build-*; do
        [ -e "$s" ] || [ -L "$s" ] || continue
        if [ -e "$s/.publishing" ] || [ -L "$s/.publishing" ]; then
            # Identical bytes from different runs can't be told apart by hash,
            # so a set whose publication didn't finish is never reported complete.
            echo "unresolved: $s records a publication that did not finish; the set may be mixed even if its hashes agree. Restore the previous set from $s/.prev, or rebuild, then remove $s" >&2
            complete=0
        else
            echo "note: $s is the staging directory of a build that is running or stopped before publishing; it changed nothing here" >&2
        fi
    done
    if [ "$complete" -eq 1 ]; then
        echo "complete: $dir"
        return 0
    fi
    return 1
}

if [ "$mode" = verify ]; then
    # A second flag isn't a directory to check; show usage, as build mode does.
    case ${1:-} in -*) usage ;; esac
    verify "${1:-$ROOT/dist}"
    exit $?
fi

# physical_path PATH: the absolute path PATH would have once created, with
# symlinks in its existing part resolved. Creates nothing.
physical_path() {
    local path=$1 existing rest="" base dir physical
    case $path in /*) ;; *) path=$PWD/$path ;; esac
    existing=$path
    while [ ! -d "$existing" ]; do
        if [ -e "$existing" ] || [ -L "$existing" ]; then
            refuse "$existing exists and is not a directory"
        fi
        base=$(basename -- "$existing" && printf '.') || return 1
        base=${base%$'\n'.}
        case $base in .|..) refuse "'.' and '..' are not allowed in a directory to be created: $1" ;; esac
        rest=/$base$rest
        dir=$(dirname -- "$existing" && printf '.') || return 1
        existing=${dir%$'\n'.}
    done
    physical=$(cd "$existing" && pwd -P && printf '.') || return 1
    physical=${physical%$'\n'.}
    printf '%s%s' "$physical" "$rest"
}

# under_build PATH: PATH (physical) is build/ or inside it. Both the lexical
# location and, if it exists, the resolved target of build/ are protected.
under_build() {
    local p=$1 b
    for b in "$ROOT/build" ${BUILD_REAL:+"$BUILD_REAL"}; do
        if [ "$p" = "$b" ] || [ "${p#"$b/"}" != "$p" ]; then
            return 0
        fi
    done
    return 1
}

# build_inputs: the files the build compiles or embeds from the main module
# and from modules replaced by a local directory (`replace ... => ./dir`, no
# version), as `go list` reports them for the current toolchain and platform,
# plus go.mod and go.sum and each such replacement's go.mod. Standard library
# packages and modules from the module cache (required or replaced by a
# module version) are not listed. Absolute paths, one per line, no repeats.
build_inputs() {
    local fld tmpl="" local_mod
    local_mod='or .Module.Main (and .Module.Replace (not .Module.Replace.Version))'
    for fld in GoFiles CgoFiles CFiles CXXFiles MFiles HFiles FFiles SFiles SwigFiles SwigCXXFiles SysoFiles EmbedFiles; do
        tmpl+="{{range .$fld}}{{\$.Dir}}/{{.}}{{\"\\n\"}}{{end}}"
    done
    tmpl+="{{if .Module.Replace}}{{.Module.Replace.GoMod}}{{\"\\n\"}}{{end}}"
    {
        (cd "$ROOT" && go list -deps -f "{{if .Module}}{{if $local_mod}}$tmpl{{end}}{{end}}" ./cmd/widevine-license-helper) || exit 1
        printf '%s\n' "$ROOT/go.mod"
        if [ -e "$ROOT/go.sum" ] || [ -L "$ROOT/go.sum" ]; then printf '%s\n' "$ROOT/go.sum"; fi
    } | awk 'NF && !seen[$0]++' || return 1
}

# source_state OUT [STAGE]: sets SRC_HEAD (commit or unknown), SRC_STATUS
# (clean, dirty or unknown), SRC_LIST (the encoded records that count) and, when the
# status is unknown, SRC_REASON. Ignored are only this script's untracked
# outputs in OUT and files inside STAGE, the staging directory this run
# created; tracked files there count like any other source. Each build input
# is also compared with HEAD by its raw bytes, not through git status: one
# that is outside the repository or isn't in HEAD, ignored files included, or
# whose raw bytes differ from its HEAD blob counts as a change. Index entries marked assume-unchanged or skip-worktree make the
# status unknown, because git status doesn't check their contents.
source_state() {
    local out=$1 stage=${2:-} top raw line source prefix="" in_repo=0 list="" inputs input rel meta path i
    local -a rels=() hashes=() entries=()
    local -A head_blob=()
    SRC_HEAD=unknown SRC_STATUS=unknown SRC_LIST="" SRC_REASON="could not read the source status"
    # A sentinel keeps command substitution from stripping newlines that are
    # part of the repository path. Remove only the command's final newline.
    top=$(git -C "$ROOT" rev-parse --show-toplevel 2>/dev/null && printf '.') || return 0
    top=${top%.}; top=${top%$'\n'}
    SRC_HEAD=$(git -C "$ROOT" rev-parse --verify -q HEAD) || { SRC_HEAD=unknown; return 0; }
    top=$(cd "$top" && pwd -P && printf '.') || return 0
    top=${top%.}; top=${top%$'\n'}
    # build_inputs currently emits newline-delimited paths; it cannot safely
    # describe paths beneath a root that itself contains a newline.
    case $ROOT$top in
        *$'\n'*) SRC_REASON="source path contains a newline, so build inputs cannot be compared safely"; return 0 ;;
    esac
    # Lowercase tags are assume-unchanged entries, S and s skip-worktree ones.
    raw=$(git -C "$top" ls-files -v) || return 0
    while IFS= read -r line; do
        case ${line:0:1} in
            [[:lower:]]|S)
                SRC_REASON="some index entries are marked assume-unchanged or skip-worktree, so git status doesn't check their contents"
                return 0 ;;
        esac
    done <<< "$raw"
    # --no-optional-locks: don't refresh (rewrite) the index while reading it.
    # fsmonitor and the untracked cache are bypassed; cached stat data is
    # still trusted here, and eol normalization and clean filters still apply,
    # which is why build inputs are also compared by their raw bytes below.
    # -z: paths come unquoted and NUL-terminated, whatever characters they
    # contain, so they can be matched against the destination's path.
    mapfile -d '' -t entries < <(git --no-optional-locks -c core.fsmonitor=false -c core.untrackedCache=false -C "$ROOT" \
        status --porcelain=v1 -z --untracked-files=all)
    wait "$!" || return 0
    case $out in
        "$top") in_repo=1 ;;
        "$top"/*) in_repo=1; prefix=${out#"$top/"}/ ;;
    esac
    for ((i = 0; i < ${#entries[@]}; i++)); do
        line=${entries[$i]}
        # A rename or copy entry is followed by its source path. Keep it as
        # a separate field; both paths may themselves contain newlines.
        source=""
        case ${line:0:2} in
            *[RC]*) i=$((i + 1)); source=${entries[$i]:-} ;;
        esac
        [ -n "$line" ] || continue
        # Other staging directories (concurrent or earlier runs, or not this
        # script's at all) count.
        if [ "$in_repo" -eq 1 ] && [ "${line:0:3}" = "?? " ]; then
            case ${line:3} in
                "$prefix$NAME"|"$prefix$NAME.sha256"|"${prefix}BUILDINFO.txt") continue ;;
            esac
            if [ -n "$stage" ]; then
                case ${line:3} in "$prefix$stage"/*) continue ;; esac
            fi
        fi
        # Length-prefix each field, since a filename can contain newlines and
        # look like another status record (or contain the rename separator).
        list+="S${#line}:$line"
        if [ -n "$source" ]; then list+="R${#source}:$source"; fi
    done
    # Ignored files don't appear above, but the build may still use them.
    inputs=$(build_inputs) || return 0
    while IFS= read -r input; do
        [ -n "$input" ] || continue
        case $input in
            "$top"/*) rels+=("${input#"$top/"}") ;;
            *) list+="O${#input}:$input" ;;
        esac
    done <<< "$inputs"
    if [ "${#rels[@]}" -gt 0 ]; then
        # Each input's blob in HEAD, and the blob of its raw bytes on disk.
        # --no-filters: the compiler reads the raw bytes, so no attributes
        # (eol/text normalization) apply and no clean filters are run; any
        # difference from the committed blob counts, even one git would
        # normalize away. A failure leaves the status unknown.
        raw=$(git --literal-pathspecs -C "$top" ls-tree -z HEAD -- "${rels[@]}" | tr '\0' '\n') || return 0
        while IFS=$'\t' read -r meta path; do
            [ -n "$path" ] && head_blob[$path]=${meta##* }
        done <<< "$raw"
        raw=$(printf '%s\n' "${rels[@]}" | git -C "$top" hash-object --no-filters --stdin-paths) || return 0
        mapfile -t hashes <<< "$raw"
        for i in "${!rels[@]}"; do
            rel=${rels[$i]}
            if [ -z "${head_blob[$rel]:-}" ]; then
                list+="N${#rel}:$rel"
            elif [ "${hashes[$i]:-}" != "${head_blob[$rel]}" ]; then
                # The current blob is included, so a further edit during the
                # build changes the list and makes the revision unknown.
                list+="M${#rel}:$rel${hashes[$i]}"
            fi
        done
    fi
    SRC_LIST=$list
    if [ -n "$list" ]; then
        SRC_STATUS=dirty
    else
        SRC_STATUS=clean
    fi
}

BUILD_REAL=""
if [ -d "$ROOT/build" ]; then
    BUILD_REAL=$(cd "$ROOT/build" && pwd -P && printf '.')
    BUILD_REAL=${BUILD_REAL%$'\n'.}
fi

OUT_ARG=${1:-$ROOT/dist}
case $OUT_ARG in -*) usage ;; esac
OUT=$(physical_path "$OUT_ARG" && printf '.')
OUT=${OUT%.}
if under_build "$OUT"; then
    refuse "$OUT_ARG is inside build/; choose another directory"
fi

export GOTOOLCHAIN=${GOTOOLCHAIN:-$VERIFIED_TOOLCHAIN}
export GOFLAGS=-mod=readonly
export GOWORK=off

# Source status before anything is created or built.
source_state "$OUT"
BEFORE_HEAD=$SRC_HEAD BEFORE_STATUS=$SRC_STATUS BEFORE_LIST=$SRC_LIST BEFORE_REASON=$SRC_REASON

mkdir -p "$OUT"
# Re-resolve after creation in case anything changed underneath.
OUT=$(cd "$OUT" && pwd -P && printf '.')
OUT=${OUT%$'\n'.}
if under_build "$OUT"; then
    refuse "$OUT_ARG is inside build/; choose another directory"
fi

# Refuse unsafe or existing outputs before building.
for f in "${OUTPUTS[@]}"; do
    target=$OUT/$f
    if [ -L "$target" ]; then
        refuse "$target is a symlink"
    elif [ -e "$target" ]; then
        if [ "$force" -ne 1 ]; then
            refuse "$target exists (use --force to replace it)"
        elif [ ! -f "$target" ]; then
            refuse "$target is not a regular file"
        fi
    fi
done

STAGE=$(mktemp -d "$OUT/.build-XXXXXX")
state=building
keep_stage=0
declare -A OURS=()

cleanup() {
    if [ "$keep_stage" -eq 0 ]; then
        rm -rf "$STAGE"
    fi
}

# set_aside F: if $OUT/F is the exact file this run published, remove it.
# Returns 0 if it was removed or nothing is there, 2 if another entry is there
# (left in place), 1 if an entry could not be put back (kept in .quarantine).
set_aside() {
    local f=$1 q=$STAGE/.quarantine
    [ -e "$OUT/$f" ] || [ -L "$OUT/$f" ] || return 0
    mkdir -p "$q"
    if ! mv -T "$OUT/$f" "$q/$f" 2>/dev/null; then
        if [ -e "$OUT/$f" ] || [ -L "$OUT/$f" ]; then return 1; fi
        return 0
    fi
    if [ ! -L "$q/$f" ] && [ -n "${OURS[$f]:-}" ] && [ "$(stat -c %d:%i "$q/$f")" = "${OURS[$f]}" ]; then
        rm -f "$q/$f"
        return 0
    fi
    # Not ours: put it back without replacing anything.
    if ln -P -T "$q/$f" "$OUT/$f" 2>/dev/null; then
        rm -f "$q/$f"
        return 2
    fi
    return 1
}

# rollback: undo this run's publication. Returns 0 when the destination is as
# before (apart from entries other processes changed), 1 otherwise.
rollback() {
    local f ok=0 rc
    trap '' INT TERM HUP
    for f in "${OUTPUTS[@]}"; do
        if [ "$force" -eq 1 ]; then
            # Still staged means this file was never renamed into place.
            if [ -e "$STAGE/$f" ] || [ -L "$STAGE/$f" ]; then continue; fi
            rc=0; set_aside "$f" || rc=$?
            if [ "$rc" -ne 0 ]; then ok=1; continue; fi
            if [ -e "$STAGE/.prev/$f" ] || [ -L "$STAGE/.prev/$f" ]; then
                if ln -P -T "$STAGE/.prev/$f" "$OUT/$f" 2>/dev/null; then
                    rm -f "$STAGE/.prev/$f"
                else
                    ok=1
                fi
            fi
        elif [ ! -L "$OUT/$f" ] && [ "$OUT/$f" -ef "$STAGE/$f" ]; then
            rc=0; set_aside "$f" || rc=$?
            if [ "$rc" -eq 1 ]; then ok=1; fi
        fi
    done
    rm -rf "$STAGE/.ours"
    return "$ok"
}

# publish_failed MESSAGE: roll back, then refuse; keep the staging directory
# if rollback fails.
publish_failed() {
    if rollback; then
        refuse "$1; this run's outputs were rolled back"
    fi
    keep_stage=1
    echo "error: $1; rollback failed: outputs in $OUT may be incomplete, and backups and set-aside entries are kept in $STAGE" >&2
    exit 1
}

on_signal() {
    trap '' INT TERM HUP
    if [ "$state" = publishing ]; then
        if rollback; then
            echo "interrupted: publication was rolled back" >&2
        else
            keep_stage=1
            echo "interrupted: rollback failed: outputs in $OUT may be incomplete, and backups and set-aside entries are kept in $STAGE" >&2
        fi
    fi
    exit "$1"
}

trap cleanup EXIT
trap 'on_signal 130' INT
trap 'on_signal 143' TERM
trap 'on_signal 129' HUP

# Publication needs GNU `ln -T`, `mv -T` and `stat -c`, and `flock`.
: > "$STAGE/.probe"
if ! ln -T "$STAGE/.probe" "$STAGE/.probe-link" 2>/dev/null || ! mv -T "$STAGE/.probe-link" "$STAGE/.probe-moved" 2>/dev/null \
    || ! stat -c %d:%i "$STAGE/.probe-moved" >/dev/null 2>&1; then
    refuse "GNU coreutils 'ln -T', 'mv -T' and 'stat -c' are required"
fi
command -v flock >/dev/null || refuse "util-linux 'flock' is required"
rm -f "$STAGE/.probe" "$STAGE/.probe-moved"

(cd "$ROOT" && go build -trimpath -buildvcs=false -o "$STAGE/$NAME" ./cmd/widevine-license-helper)
chmod 0755 "$STAGE/$NAME"

# With an exact toolchain such as go1.26.11, make sure that is what built it.
# Run from the staging directory so the name printed before the version has
# no spaces, whatever the destination's path.
built=$(cd "$STAGE" && go version "$NAME" | awk '{print $2}')
case "$GOTOOLCHAIN" in
    go[0-9]*.*)
        want=${GOTOOLCHAIN%%+*}
        if [ "$built" != "$want" ]; then
            echo "error: built with $built, expected $want" >&2
            exit 1
        fi
        ;;
esac

# Source status after the build; any change makes the revision unknown.
source_state "$OUT" "${STAGE##*/}"
if [ "$BEFORE_HEAD" = unknown ] || [ "$BEFORE_STATUS" = unknown ] || [ "$SRC_STATUS" = unknown ]; then
    if [ "$BEFORE_STATUS" = unknown ]; then reason=$BEFORE_REASON; else reason=$SRC_REASON; fi
    echo "warning: $reason; recording source_commit as unknown" >&2
    commit=unknown
elif [ "$BEFORE_HEAD" != "$SRC_HEAD" ] || [ "$BEFORE_STATUS" != "$SRC_STATUS" ] || [ "$BEFORE_LIST" != "$SRC_LIST" ]; then
    echo "warning: the source changed during the build; recording source_commit as unknown" >&2
    commit=unknown
elif [ "$BEFORE_STATUS" = dirty ]; then
    commit="$BEFORE_HEAD-dirty"
else
    commit=$BEFORE_HEAD
fi

# The staging directory is new and private, so these redirections cannot
# follow a pre-existing symlink.
hash=$(file_sha256 "$STAGE/$NAME")
printf '%s  %s\n' "$hash" "$NAME" > "$STAGE/$NAME.sha256"
{
    echo "source_commit: $commit"
    echo "source_check: git status, and go list build inputs compared with HEAD by raw bytes, before and after the build; not proof of the exact compiled source"
    echo "gotoolchain: $GOTOOLCHAIN"
    echo "verified_toolchain: $VERIFIED_TOOLCHAIN"
    echo "binary_sha256: $hash"
    echo
    (cd "$STAGE" && go version -m "$NAME")
} > "$STAGE/BUILDINFO.txt"
# Keep a private link to each new file until publication or rollback is
# over: while it exists, the file's inode can't be freed and reused by another
# file, so the device-and-inode checks in rollback can't match a stranger.
mkdir "$STAGE/.ours"
for f in "${OUTPUTS[@]}"; do
    OURS[$f]=$(stat -c %d:%i "$STAGE/$f")
    ln -T "$STAGE/$f" "$STAGE/.ours/$f"
done

# One publisher per destination at a time, until the whole set is in place.
exec 9<"$OUT"
flock -w 600 9 || refuse "timed out waiting for the publication lock on $OUT"

# Marks the publication as started until the set is complete or rolled back;
# --verify reports a destination with a leftover marker as unresolved.
: > "$STAGE/.publishing"
state=publishing
if [ "$force" -eq 1 ]; then
    mkdir "$STAGE/.prev"
    # Keep the current set (hard links; a symlink is linked, not followed).
    for f in "${OUTPUTS[@]}"; do
        if [ -e "$OUT/$f" ] || [ -L "$OUT/$f" ]; then
            ln -P -T "$OUT/$f" "$STAGE/.prev/$f" 2>/dev/null || publish_failed "could not keep a backup of $OUT/$f"
        fi
    done
    for f in "${OUTPUTS[@]}"; do
        mv -f -T "$STAGE/$f" "$OUT/$f" 2>/dev/null || publish_failed "could not replace $OUT/$f"
    done
else
    for f in "${OUTPUTS[@]}"; do
        ln -T "$STAGE/$f" "$OUT/$f" 2>/dev/null || publish_failed "$OUT/$f appeared during the build (use --force to replace it)"
    done
fi
state=published
rm -rf "$STAGE/.ours" "$STAGE/.publishing"

cat "$OUT/$NAME.sha256"
echo "go: $built  commit: $commit"
