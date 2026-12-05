#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <grp.h>
#include <linux/capability.h>
#include <linux/limits.h>
#include <pwd.h>
#include <sched.h>
#include <seccomp.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/capability.h>
#include <sys/mount.h>
#include <sys/prctl.h>
#include <sys/resource.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/utsname.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

struct child_config {
    int argc;
    uid_t uid;
    int fd;
    char *hostname;
    char **argv;
    char *mount_dir;
};

// <<capabilities>>

// <<mounts>>

// <<syscalls>>

// <<resources>>

// <<child>>

#define STACK_SIZE (1024 * 1024)

/*
 clone()
    ↓
 PID + UTS + mount namespaces
    ↓
 rootfs / pivot_root
    ↓
 cgroup v2
    ↓
 memory.max
 cpu.max
 pids.max
    ↓
 execve("/bin/sh")
 */

int generate_hostname(char *buff, size_t len) {
    static const char *suits[] = {"swords", "wands", "pentacles", "cups"};
    static const char *minor[] = {"ace",  "two",    "three", "four", "five",
                                  "six",  "seven",  "eight", "nine", "ten",
                                  "page", "knight", "queen", "king"};
    static const char *major[] = {
        "fool",       "magician", "high-priestess", "empress",  "emperor",
        "hierophant", "lovers",   "chariot",        "strength", "hermit",
        "wheel",      "justice",  "hanged-man",     "death",    "temperance",
        "devil",      "tower",    "star",           "moon",     "sun",
        "judgment",   "world"};
    struct timespec now = {0};
    clock_gettime(CLOCK_MONOTONIC, &now);
    size_t ix = now.tv_nsec % 78;
    if (ix < sizeof(major) / sizeof(*major)) {
        snprintf(buff, len, "%05lx-%s", now.tv_sec, major[ix]);
    } else {
        ix -= sizeof(major) / sizeof(*major);
        snprintf(buff, len, "%05lxc-%s-of-%s", now.tv_sec,
                 minor[ix % (sizeof(minor) / sizeof(*minor))],
                 suits[ix / (sizeof(minor) / sizeof(*minor))]);
    }
    return 0;
}

int child(void *arg) {
    char buf[64] = {0};
    generate_hostname(buf, 12);

    if (sethostname(buf, 11) == -1) {
        perror("sethostname");
        return 1;
    }

    execl("/bin/sh", "sh", NULL);
    perror("execly");

    return 1;
}

int main() {

    int err = 0;
    char *stack = malloc(STACK_SIZE);
    if (!stack) {
        goto error;
    }

    char buf[64] = {0};

    generate_hostname(buf, 12);

    printf("buff: %s\n", buf);

    free(stack);

error:
    err = 1;

    return err;
}
