/**************************************************************************/
/*  spx_asset_fs.cpp                                                      */
/**************************************************************************/
/*                         This file is part of:                          */
/*                             GODOT ENGINE                               */
/*                        https://godotengine.org                         */
/**************************************************************************/
/* Copyright (c) 2014-present Godot Engine contributors (see AUTHORS.md). */
/* Copyright (c) 2007-2014 Juan Linietsky, Ariel Manzur.                  */
/*                                                                        */
/* Permission is hereby granted, free of charge, to any person obtaining  */
/* a copy of this software and associated documentation files (the        */
/* "Software"), to deal in the Software without restriction, including    */
/* without limitation the rights to use, copy, modify, merge, publish,    */
/* distribute, sublicense, and/or sell copies of the Software, and to     */
/* permit persons to whom the Software is furnished to do so, subject to  */
/* the following conditions:                                              */
/*                                                                        */
/* The above copyright notice and this permission notice shall be         */
/* included in all copies or substantial portions of the Software.        */
/*                                                                        */
/* THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND,        */
/* EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF     */
/* MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. */
/* IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY   */
/* CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT,   */
/* TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE      */
/* SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.                 */
/**************************************************************************/

#include "spx_asset_fs.h"

#include "core/io/dir_access.h"
#include "core/io/image_loader.h"

#ifdef UNIX_ENABLED
#include "drivers/unix/dir_access_unix.h"
#include "drivers/unix/file_access_unix.h"

namespace {

// Keep Godot's streaming file implementation, but skip the backslash
// normalization in FileAccess::fix_path for physical project files only.
class ProjectFileAccess final : public FileAccessUnix {
protected:
	String fix_path(const String &p_path) const override { return p_path; }
};

class ProjectDirAccess final : public DirAccessUnix {
public:
	PackedStringArray list_directories(const String &p_path) {
		// change_dir also simplifies relative paths and rewrites backslashes.
		current_dir = p_path;
		return get_directories();
	}
};

} // namespace
#endif

namespace SpxAssetFS {

static bool is_posix_path(const String &p_path) {
#ifdef UNIX_ENABLED
	return !p_path.contains("://");
#else
	return false;
#endif
}

bool has_literal_backslash(const String &p_path) {
	return p_path.contains("\\") && is_posix_path(p_path);
}

static Ref<FileAccess> open_literal(const String &p_path) {
#ifdef UNIX_ENABLED
	Ref<ProjectFileAccess> file;
	file.instantiate();
	if (file->reopen(p_path, FileAccess::READ) == OK) {
		return file;
	}
#endif
	return {};
}

Ref<FileAccess> open(const String &p_path) {
	return has_literal_backslash(p_path) ? open_literal(p_path) : FileAccess::open(p_path, FileAccess::READ);
}

Vector<uint8_t> read_bytes(const Ref<FileAccess> &p_file) {
	// The decoders take signed 32-bit lengths. Reject partial reads too.
	const uint64_t length = p_file->get_length();
	ERR_FAIL_COND_V(length > INT32_MAX, Vector<uint8_t>());
	const Vector<uint8_t> data = p_file->get_buffer(length);
	ERR_FAIL_COND_V(uint64_t(data.size()) != length, Vector<uint8_t>());
	return data;
}

Ref<Image> load_image(const String &p_path) {
	Ref<FileAccess> file;
	if (has_literal_backslash(p_path)) {
		file = open_literal(p_path);
		// A null handle tells ImageLoader to open the normalized path instead.
		if (file.is_null()) {
			return {};
		}
	}
	Ref<Image> image;
	image.instantiate();
	return ImageLoader::load_image(p_path, image, file) == OK ? image : Ref<Image>();
}

PackedStringArray get_directories(const String &p_path) {
#ifdef UNIX_ENABLED
	if (has_literal_backslash(p_path)) {
		Ref<ProjectDirAccess> dir;
		dir.instantiate();
		return dir->list_directories(p_path);
	}
#endif
	return DirAccess::get_directories_at(p_path);
}

String get_base_dir(const String &p_path) {
	if (!is_posix_path(p_path)) {
		return p_path.get_base_dir();
	}
	const int slash = p_path.rfind_char('/');
	return slash < 0 ? String() : p_path.left(MAX(1, slash));
}

String get_file(const String &p_path) {
	if (!is_posix_path(p_path)) {
		return p_path.get_file();
	}
	return p_path.substr(p_path.rfind_char('/') + 1);
}

} // namespace SpxAssetFS
