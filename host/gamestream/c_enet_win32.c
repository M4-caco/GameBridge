#ifdef _WIN32
#include <winsock2.h>
#include <windows.h>
// win32.c declares QOS_FLOWID as UINT32; older MinGW headers agree and newer ones say ULONG. Same size: use one name.
#define UINT32 ULONG
#endif
#include "enet/win32.c"
