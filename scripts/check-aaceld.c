// Optional Linux ABI smoke check: cc check-aaceld.c -ldl -o check-aaceld
#include <dlfcn.h>
#include <stdio.h>
int main(int argc,char **argv){
  if(argc!=2)return 1;
  void *lib=dlopen(argv[1],RTLD_NOW|RTLD_LOCAL);
  if(!lib){fprintf(stderr,"%s\n",dlerror());return 2;}
  void *(*open_decoder)(int,unsigned)=dlsym(lib,"aacDecoder_Open");
  int (*configure)(void *,unsigned char **,unsigned *)=dlsym(lib,"aacDecoder_ConfigRaw");
  void (*close_decoder)(void *)=dlsym(lib,"aacDecoder_Close");
  if(!open_decoder||!configure||!close_decoder)return 3;
  void *d=open_decoder(0,1);if(!d)return 4;
  unsigned char asc[]={0xf8,0xe6,0x50,0},*p=asc;unsigned size=4;
  int status=configure(d,&p,&size);close_decoder(d);
  if(status){fprintf(stderr,"config: %x\n",status);return 5;}
  puts("native AAC-ELD configured");return 0;
}
