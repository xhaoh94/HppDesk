//go:build windows && amd64 && cgo

// SPDX-License-Identifier: AGPL-3.0-only
package main

/*
#include <windows.h>
#include <wchar.h>
static unsigned hp_display_id(const wchar_t *device) {
    const wchar_t *name=wcsrchr(device,L'\\');
    if (!name || _wcsnicmp(name+1,L"DISPLAY",7)!=0) return 0;
    return wcstoul(name+8,NULL,10);
}
static int hp_displays(unsigned *dst, int count) {
    DISPLAY_DEVICEW d={.cb=sizeof(d)};
    int n=0;
    for (DWORD i=0; n<count && EnumDisplayDevicesW(NULL,i,&d,0); ++i) {
        if (!(d.StateFlags & DISPLAY_DEVICE_ATTACHED_TO_DESKTOP)) continue;
        DEVMODEW mode={.dmSize=sizeof(mode)};
        if(!EnumDisplaySettingsW(d.DeviceName,ENUM_CURRENT_SETTINGS,&mode)) continue;
        unsigned id=hp_display_id(d.DeviceName);
        if (!id || !mode.dmPelsWidth || !mode.dmPelsHeight) continue;
        dst[0]=id;
        dst[1]=mode.dmPelsWidth;
        dst[2]=mode.dmPelsHeight;
        dst[3]=(d.StateFlags & DISPLAY_DEVICE_PRIMARY_DEVICE)!=0;
        dst[4]=_wcsicmp(d.DeviceString,L"USB Mobile Monitor Virtual Display")==0?2:
          (wcsstr(d.DeviceString,L"Virtual Display") || wcsstr(d.DeviceString,L"Indirect Display"))?1:0;
        ++n;dst+=5;
    }
    return n;
}

// Windows promotes a newly attached indirect display to primary at 0,0 and
// shifts the physical desktop right. Remember the original active layout so
// the physical displays can be put back and the new output appended on the
// right, without changing device numbering or input/capture bounds.
#define HP_MAX_LAYOUT 16
typedef struct { wchar_t name[32]; LONG x,y,w,h; } hp_layout_item;
static hp_layout_item hp_saved_layout[HP_MAX_LAYOUT];
static int hp_saved_layout_count;

static int hp_source_name(const DISPLAYCONFIG_PATH_SOURCE_INFO *src, wchar_t *out, size_t cap) {
    DISPLAYCONFIG_SOURCE_DEVICE_NAME n;
    memset(&n,0,sizeof(n));
    n.header.type=DISPLAYCONFIG_DEVICE_INFO_GET_SOURCE_NAME;
    n.header.size=sizeof(n);
    n.header.adapterId=src->adapterId;
    n.header.id=src->id;
    if (DisplayConfigGetDeviceInfo(&n.header)!=ERROR_SUCCESS) return 0;
    wcsncpy(out,n.viewGdiDeviceName,cap-1);
    out[cap-1]=0;
    return out[0]!=0;
}

static int hp_active_paths(DISPLAYCONFIG_PATH_INFO *paths, UINT32 *pathCount,
                           DISPLAYCONFIG_MODE_INFO *modes, UINT32 *modeCount) {
    UINT32 pc=0, mc=0;
    if (GetDisplayConfigBufferSizes(QDC_ONLY_ACTIVE_PATHS,&pc,&mc)!=ERROR_SUCCESS) return 0;
    if (pc>*pathCount || mc>*modeCount) return 0;
    if (QueryDisplayConfig(QDC_ONLY_ACTIVE_PATHS,&pc,paths,&mc,modes,NULL)!=ERROR_SUCCESS) return 0;
    *pathCount=pc;
    *modeCount=mc;
    return 1;
}

static int hp_save_display_layout(void) {
    DISPLAYCONFIG_PATH_INFO paths[HP_MAX_LAYOUT];
    DISPLAYCONFIG_MODE_INFO modes[HP_MAX_LAYOUT*2];
    UINT32 pc=HP_MAX_LAYOUT, mc=HP_MAX_LAYOUT*2;
    hp_saved_layout_count=0;
    if (!hp_active_paths(paths,&pc,modes,&mc)) return 0;
    for (UINT32 i=0; i<pc && hp_saved_layout_count<HP_MAX_LAYOUT; ++i) {
        wchar_t name[32];
        if (!hp_source_name(&paths[i].sourceInfo,name,32)) continue;
        UINT32 mi=paths[i].sourceInfo.modeInfoIdx;
        if (mi>=mc || modes[mi].infoType!=DISPLAYCONFIG_MODE_INFO_TYPE_SOURCE) continue;
        hp_layout_item *it=&hp_saved_layout[hp_saved_layout_count++];
        wcsncpy(it->name,name,31);
        it->name[31]=0;
        it->x=modes[mi].sourceMode.position.x;
        it->y=modes[mi].sourceMode.position.y;
        it->w=(LONG)modes[mi].sourceMode.width;
        it->h=(LONG)modes[mi].sourceMode.height;
    }
    return hp_saved_layout_count>0;
}

static int hp_restore_display_layout(void) {
    DISPLAYCONFIG_PATH_INFO paths[HP_MAX_LAYOUT];
    DISPLAYCONFIG_MODE_INFO modes[HP_MAX_LAYOUT*2];
    UINT32 pc=HP_MAX_LAYOUT, mc=HP_MAX_LAYOUT*2;
    if (!hp_active_paths(paths,&pc,modes,&mc) || hp_saved_layout_count<=0) return 0;
    LONG right=0;
    for (int i=0; i<hp_saved_layout_count; ++i) {
        LONG r=hp_saved_layout[i].x+hp_saved_layout[i].w;
        if (r>right) right=r;
    }
    int placedNew=0;
    for (UINT32 i=0; i<pc; ++i) {
        wchar_t name[32];
        if (!hp_source_name(&paths[i].sourceInfo,name,32)) continue;
        UINT32 mi=paths[i].sourceInfo.modeInfoIdx;
        if (mi>=mc || modes[mi].infoType!=DISPLAYCONFIG_MODE_INFO_TYPE_SOURCE) continue;
        int found=-1;
        for (int j=0; j<hp_saved_layout_count; ++j) {
            if (_wcsicmp(name,hp_saved_layout[j].name)==0) { found=j; break; }
        }
        if (found>=0) {
            modes[mi].sourceMode.position.x=hp_saved_layout[found].x;
            modes[mi].sourceMode.position.y=hp_saved_layout[found].y;
        } else {
            modes[mi].sourceMode.position.x=right;
            modes[mi].sourceMode.position.y=0;
            right+=(LONG)modes[mi].sourceMode.width;
            placedNew=1;
        }
    }
    if (!placedNew) return 0;
    LONG rc=SetDisplayConfig(pc,paths,mc,modes,
        SDC_USE_SUPPLIED_DISPLAY_CONFIG|SDC_APPLY|SDC_ALLOW_CHANGES);
    return rc==ERROR_SUCCESS;
}

static int hp_is_amyuni_display(const wchar_t *device) {
    unsigned data[32][5];
    int n=hp_displays(&data[0][0],32);
    unsigned id=hp_display_id(device);
    for (int i=0;i<n;++i) if (data[i][0]==id) return data[i][4]==2;
    return 0;
}

// Keep physical displays where they are and lay all Amyuni outputs out from
// left to right after the rightmost physical display. Resizing one virtual
// desktop never leaves another one overlapping or behind the primary output.
static int hp_reflow_displays(void) {
    DISPLAYCONFIG_PATH_INFO paths[HP_MAX_LAYOUT];
    DISPLAYCONFIG_MODE_INFO modes[HP_MAX_LAYOUT*2];
    UINT32 pc=HP_MAX_LAYOUT, mc=HP_MAX_LAYOUT*2;
    if (!hp_active_paths(paths,&pc,modes,&mc)) return 0;
    LONG right=0;
    int virt[HP_MAX_LAYOUT], vn=0;
    for (UINT32 i=0; i<pc && vn<HP_MAX_LAYOUT; ++i) {
        wchar_t name[32];
        if (!hp_source_name(&paths[i].sourceInfo,name,32)) continue;
        UINT32 mi=paths[i].sourceInfo.modeInfoIdx;
        if (mi>=mc || modes[mi].infoType!=DISPLAYCONFIG_MODE_INFO_TYPE_SOURCE) continue;
        if (hp_is_amyuni_display(name)) {
            virt[vn++]=i;
        } else {
            LONG r=modes[mi].sourceMode.position.x+(LONG)modes[mi].sourceMode.width;
            if (r>right) right=r;
        }
    }
    if (vn==0) return 1;
    for (int i=1; i<vn; ++i) {
        int cur=virt[i];
        UINT32 cm=paths[cur].sourceInfo.modeInfoIdx;
        int j=i-1;
        while (j>=0) {
            int prev=virt[j];
            UINT32 pm=paths[prev].sourceInfo.modeInfoIdx;
            bool after = modes[pm].sourceMode.position.x<modes[cm].sourceMode.position.x ||
                (modes[pm].sourceMode.position.x==modes[cm].sourceMode.position.x &&
                 paths[prev].sourceInfo.id<=paths[cur].sourceInfo.id);
            if (after) break;
            virt[j+1]=prev;
            --j;
        }
        virt[j+1]=cur;
    }
    LONG x=right;
    for (int i=0; i<vn; ++i) {
        UINT32 mi=paths[virt[i]].sourceInfo.modeInfoIdx;
        modes[mi].sourceMode.position.x=x;
        modes[mi].sourceMode.position.y=0;
        x+=(LONG)modes[mi].sourceMode.width;
    }
    LONG rc=SetDisplayConfig(pc,paths,mc,modes,
        SDC_USE_SUPPLIED_DISPLAY_CONFIG|SDC_APPLY|SDC_ALLOW_CHANGES);
    return rc==ERROR_SUCCESS;
}

// Change one virtual output's mode without writing registry preferences.
// Revalidate that the output still exists and is still an Amyuni virtual display.
static int hp_set_extension_mode(unsigned id, unsigned width, unsigned height) {
    DISPLAY_DEVICEW d={.cb=sizeof(d)};
    for (DWORD i=0; EnumDisplayDevicesW(NULL,i,&d,0); ++i) {
        if (!(d.StateFlags & DISPLAY_DEVICE_ATTACHED_TO_DESKTOP) ||
            (d.StateFlags & DISPLAY_DEVICE_PRIMARY_DEVICE) ||
            _wcsicmp(d.DeviceString,L"USB Mobile Monitor Virtual Display")) continue;
        if (hp_display_id(d.DeviceName)!=id) continue;
        // ChangeDisplaySettingsEx resets an omitted position to 0,0. That turns
        // the new output into the Windows primary display and renumbers the
        // physical display mid-session, invalidating capture and input bounds.
        // Always keep the current extended position and apply the mode and
        // position together.
        DEVMODEW cur={.dmSize=sizeof(cur)};
        if (!EnumDisplaySettingsW(d.DeviceName,ENUM_CURRENT_SETTINGS,&cur)) return 0;
        LONG px=cur.dmPosition.x, py=cur.dmPosition.y;
        if (px==0 && py==0) {
            DISPLAY_DEVICEW primary={.cb=sizeof(primary)};
            for (DWORD j=0; EnumDisplayDevicesW(NULL,j,&primary,0); ++j) {
                if (!(primary.StateFlags & DISPLAY_DEVICE_ATTACHED_TO_DESKTOP) ||
                    !(primary.StateFlags & DISPLAY_DEVICE_PRIMARY_DEVICE)) {
                    primary.cb=sizeof(primary);
                    continue;
                }
                DEVMODEW pm={.dmSize=sizeof(pm)};
                if (EnumDisplaySettingsW(primary.DeviceName,ENUM_CURRENT_SETTINGS,&pm) && pm.dmPelsWidth>0) {
                    px=pm.dmPosition.x+pm.dmPelsWidth;
                    py=pm.dmPosition.y;
                    break;
                }
                primary.cb=sizeof(primary);
            }
            if (px==0 && py==0) px=cur.dmPelsWidth;
        }
        if (cur.dmPelsWidth==width && cur.dmPelsHeight==height &&
            cur.dmPosition.x==px && cur.dmPosition.y==py) {
            hp_reflow_displays();
            return 1;
        }
        DEVMODEW mode={.dmSize=sizeof(mode)};
        mode.dmFields=DM_PELSWIDTH|DM_PELSHEIGHT|DM_POSITION;
        mode.dmPelsWidth=width;
        mode.dmPelsHeight=height;
        mode.dmPosition.x=px;
        mode.dmPosition.y=py;
        if (ChangeDisplaySettingsExW(d.DeviceName,&mode,NULL,CDS_TEST,NULL)!=DISP_CHANGE_SUCCESSFUL) return 0;
        if (ChangeDisplaySettingsExW(d.DeviceName,&mode,NULL,0,NULL)!=DISP_CHANGE_SUCCESSFUL) return 0;
        hp_reflow_displays();
        return 1;
    }
    return 0;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"golang.org/x/sys/windows"
	"hppet/internal/remote"
)

func windowsScreens() (list []remote.Screen, amyuni []uint32) {
	var data [32][5]C.uint
	n := int(C.hp_displays(&data[0][0], C.int(len(data))))
	for _, d := range data[:n] {
		id := uint32(d[0])
		if d[4] == 2 {
			amyuni = append(amyuni, id)
		}
		s := remote.Screen{ID: id, Name: fmt.Sprintf("显示器 %d", id), Width: int(d[1]), Height: int(d[2]), Primary: d[3] != 0, Virtual: d[4] != 0}
		list = append(list, s)
		if s.Primary {
			list[0], list[len(list)-1] = s, list[0]
		}
	}
	return list, amyuni
}

func localScreens() []remote.Screen { list, _ := windowsScreens(); return list }

// Amyuni USB Mobile Monitor 的接口可以重复挂载多个输出，但移除命令
// 总是移除最后创建的输出（倒序）。调用方保证只操作本会话创建的屏幕。
func monitorInterface() (string, error) {
	id, err := windows.GUIDFromString("{b5ffd75f-da40-4353-8ff8-b6daf6f1d8ca}")
	if err != nil {
		return "", err
	}
	paths, err := windows.CM_Get_Device_Interface_List("", &id, windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
	if err != nil || len(paths) != 1 {
		return "", errors.New("未找到可用的 Amyuni 虚拟显示驱动")
	}
	return paths[0], nil
}

func canExtend() bool {
	if _, active := windowsScreens(); len(active) > 0 {
		return false
	}
	_, err := monitorInterface()
	return err == nil
}

func extensionReady(owned []uint32) bool {
	list, active := windowsScreens()
	if len(list) >= remote.MaxScreens {
		return false
	}
	for _, id := range active {
		if !slices.Contains(owned, id) {
			return false
		}
	}
	_, err := monitorInterface()
	return err == nil
}

func extensionModes() []remote.ScreenMode {
	return remote.DefaultVirtualModes()
}

func attachMonitor(path string, add bool) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	var cmd [4]byte
	if add {
		cmd[0] = 0x10
	}
	var n uint32
	return windows.DeviceIoControl(h, 2307084, &cmd[0], 4, nil, 0, &n, nil)
}

func createExtension(width, height int) (*extensionHandle, error) {
	if width <= 0 || height <= 0 {
		width, height = 1920, 1080
	}
	path, err := monitorInterface()
	if err != nil {
		return nil, err
	}
	before, _ := windowsScreens()
	if len(before) == 0 || len(before) >= remote.MaxScreens {
		return nil, errors.New("没有可用的显示输出")
	}
	// Windows 会把新挂载的间接显示器设为主屏并移动物理屏；先记录
	// 原布局，等新输出出现后由系统原子地恢复物理屏并把它放到右侧。
	_ = C.hp_save_display_layout()
	if err = attachMonitor(path, true); err != nil {
		return nil, fmt.Errorf("无法启用虚拟屏幕 (%w)", err)
	}
	detach := func() {
		_ = attachMonitor(path, false)
	}
	newVirtual := func() remote.Screen {
		list, _ := windowsScreens()
		if len(list) != len(before)+1 {
			return remote.Screen{}
		}
		for _, s := range list {
			if s.Virtual && !hasScreen(before, s.ID) {
				return s
			}
		}
		return remote.Screen{}
	}
	var created remote.Screen
	for until := time.Now().Add(2300 * time.Millisecond); time.Now().Before(until) && created.ID == 0; {
		time.Sleep(100 * time.Millisecond)
		created = newVirtual()
	}
	if created.ID == 0 {
		if list, _ := windowsScreens(); len(list) == len(before) {
			detach()
		}
		return nil, errors.New("系统未启用独立扩展屏，请检查显示驱动与扩展模式")
	}
	if C.hp_restore_display_layout() == 0 {
		detach()
		return nil, errors.New("无法恢复物理主屏布局")
	}
	// 恢复后重新确认新输出仍以非主屏的扩展模式存在。
	for until := time.Now().Add(1500 * time.Millisecond); time.Now().Before(until); {
		for _, s := range localScreens() {
			if s.ID == created.ID && s.Virtual && !s.Primary {
				created = s
				goto layoutReady
			}
		}
		if s := newVirtual(); s.ID != 0 && !s.Primary {
			created = s
			goto layoutReady
		}
		time.Sleep(50 * time.Millisecond)
	}
	detach()
	return nil, errors.New("系统未启用独立扩展屏，请检查显示驱动与扩展模式")

layoutReady:
	apply := func(w, h int) bool {
		return C.hp_set_extension_mode(C.uint(created.ID), C.uint(w), C.uint(h)) != 0
	}
	if !apply(width, height) {
		if width == 1920 && height == 1080 || !apply(1920, 1080) {
			// 回滚刚创建的输出。
			detach()
			return nil, errors.New("虚拟屏幕不支持该分辨率")
		}
	}
	var screen remote.Screen
	found := false
	for deadline := time.Now().Add(1500 * time.Millisecond); time.Now().Before(deadline); {
		for _, s := range localScreens() {
			if s.ID == created.ID && !s.Primary && s.Virtual {
				screen, found = s, true
				break
			}
		}
		if found {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !found {
		detach()
		return nil, errors.New("调整虚拟屏幕分辨率时显示输出已改变")
	}
	handle := &extensionHandle{screen: screen}
	handle.remove = func() error {
		_, active := windowsScreens()
		if !slices.Contains(active, created.ID) {
			return nil
		}
		// Amyuni 倒序移除：只允许移除最后创建的虚拟输出。
		if top := slices.Max(active); top != created.ID {
			return errors.New("请先移除最后创建的虚拟桌面")
		}
		if err := attachMonitor(path, false); err != nil {
			return err
		}
		for deadline := time.Now().Add(1500 * time.Millisecond); time.Now().Before(deadline); {
			_, active := windowsScreens()
			if !slices.Contains(active, created.ID) {
				return nil
			}
			time.Sleep(50 * time.Millisecond)
		}
		return errors.New("系统尚未移除虚拟屏幕")
	}
	handle.resize = func(w, h int) (remote.Screen, error) {
		if !hasScreen(localScreens(), created.ID) {
			return remote.Screen{}, errors.New("虚拟桌面已不存在")
		}
		if C.hp_set_extension_mode(C.uint(created.ID), C.uint(w), C.uint(h)) == 0 {
			return remote.Screen{}, errors.New("该虚拟桌面不支持此分辨率")
		}
		for deadline := time.Now().Add(1500 * time.Millisecond); time.Now().Before(deadline); {
			for _, s := range localScreens() {
				if s.ID == created.ID && s.Width == w && s.Height == h {
					return s, nil
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		return remote.Screen{}, errors.New("调整虚拟桌面分辨率超时")
	}
	return handle, nil
}
