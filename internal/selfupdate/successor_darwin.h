void *typhonLaunchSuccessor(const char *options, int *pid, char **message);
int typhonSuccessorExited(void *handle);
int typhonStopSuccessor(void *handle);
void typhonReleaseSuccessor(void *handle);
