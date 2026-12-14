#include <stdint.h>
#include <stdlib.h>

typedef struct {
    void *data;
    int size;
    const char *error;
} MirageVaultResult;

MirageVaultResult mirage_vault_directory(uintptr_t vm, uintptr_t context);
MirageVaultResult mirage_vault_crypt(uintptr_t vm, int encrypt,
    const void *id, int id_size, const void *data, int size);
void mirage_vault_free(MirageVaultResult result);
