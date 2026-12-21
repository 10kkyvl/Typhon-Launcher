//go:build darwin && cgo

package wine

/*
#include <libproc.h>
#include <sys/proc_info.h>
#include <string.h>

// Read file names only. CrossOver can reparent a game before our first
// snapshot. The pid and start second must still refer to the same loader.
static int typhon_wine_image(int pid, uint64_t created, char *loader, char *image) {
    struct proc_bsdinfo info;
    if (pid <= 0 || proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &info, sizeof(info)) != sizeof(info) ||
        info.pbi_start_tvsec != created || proc_pidpath(pid, loader, PROC_PIDPATHINFO_MAXSIZE) <= 0) {
        return 0;
    }
    const char *name = strrchr(loader, '/');
    if (!name || (strcmp(name, "/wine") && strcmp(name, "/wine64") &&
                  strcmp(name, "/wine-preloader") && strcmp(name, "/wine64-preloader"))) {
        return 0;
    }

    // Bound the work per relative command. Never infer a path from argv
    // or try secondary images when the first executable does not match.
    uint64_t address = 0;
    for (int i = 0; i < 2048; i++) {
        struct proc_regionwithpathinfo row = {0};
        if (proc_pidinfo(pid, PROC_PIDREGIONPATHINFO, address, &row, sizeof(row)) != sizeof(row)) break;
        const char *path = row.prp_vip.vip_path;
        size_t n = strnlen(path, MAXPATHLEN);
        if (n > 4 && n < MAXPATHLEN && !strcasecmp(path + n - 4, ".exe")) {
            struct proc_bsdinfo current;
            if (proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &current, sizeof(current)) != sizeof(current) ||
                current.pbi_start_tvsec != created || current.pbi_start_tvusec != info.pbi_start_tvusec) {
                return 0;
            }
            memcpy(image, path, n + 1);
            return 1;
        }
        uint64_t end = row.prp_prinfo.pri_address + row.prp_prinfo.pri_size;
        if (end <= address) break;
        address = end;
    }
    return 0;
}
*/
import "C"

import (
	"math"
	"time"
)

func wineImage(pid int, created time.Time) (string, string) {
	if pid <= 0 || pid > math.MaxInt32 || created.Unix() <= 0 {
		return "", ""
	}
	var loader [C.PROC_PIDPATHINFO_MAXSIZE]C.char
	var image [C.MAXPATHLEN]C.char
	if C.typhon_wine_image(C.int(pid), C.uint64_t(created.Unix()), &loader[0], &image[0]) == 0 {
		return "", ""
	}
	return C.GoString(&loader[0]), C.GoString(&image[0])
}
